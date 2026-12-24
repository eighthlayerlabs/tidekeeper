#!/usr/bin/env bash
# Chart end-to-end test in the kind cluster "tidekeeper" (refuses any
# non-kind context) against the local registry:3: builds the oci image,
# loads it into kind, installs the chart as a Job and checks the run.
#   1. Without the apply key: a plan; an old image a Deployment uses is
#      blocked-in-use, an old unused one is planned for deletion.
#   2. With both keys: the old unused image is deleted, the used one kept.
# Usage (through make): make registry-up kind-up test-e2e
source "$(dirname "$0")/lib.sh"
require_dev

NAME=tidekeeper
NS=tidekeeper-e2e
IMAGE_REPO=e2e.local
TAG=e2e
REG=tidekeeper-registry:5000
mkdir -p tmp/kind
kind get clusters | grep -qx "$NAME" || die "kind cluster '${NAME}' not found: run 'make kind-up' first"
kind get kubeconfig --name "$NAME" --internal > tmp/kind/admin.kubeconfig
chmod 600 tmp/kind/admin.kubeconfig
export KUBECONFIG=tmp/kind/admin.kubeconfig
ctx="$(kubectl config current-context)"
[[ "$ctx" == kind-* ]] || die "context '${ctx}' is not a kind context; refusing"
docker inspect tidekeeper-registry > /dev/null 2>&1 || die "no local registry: run 'make registry-up' first"
docker network connect kind tidekeeper-registry 2> /dev/null || true

# The release Dockerfile needs BuildKit, which the dev container's docker
# client lacks; the e2e image is the same static binary on the same pinned
# distroless base (CI builds and scans the release images).
info "building ${IMAGE_REPO}/tidekeeper-oci:${TAG} and loading it into kind"
ctxdir=tmp/e2e/image
mkdir -p "$ctxdir"
CGO_ENABLED=0 GOOS=linux GOARCH="$(go env GOARCH)" go build -trimpath -ldflags '-s -w' -o "$ctxdir/tidekeeper" ./cmd/tidekeeper-oci
runtime="$(sed -n 's/^ARG RUNTIME_IMAGE=//p' build/Dockerfile)"
printf 'FROM %s\nCOPY tidekeeper /usr/local/bin/tidekeeper\nUSER 65532:65532\nENTRYPOINT ["/usr/local/bin/tidekeeper"]\n' "$runtime" > "$ctxdir/Dockerfile"
docker build -q -t "${IMAGE_REPO}/tidekeeper-oci:${TAG}" "$ctxdir" > /dev/null
kind load docker-image "${IMAGE_REPO}/tidekeeper-oci:${TAG}" --name "$NAME" > /dev/null

info "seeding the demo images"
go run ./test/integration/seed/cmd/tk-seed -endpoint "$REG" 2> /dev/null

kubectl delete namespace "$NS" --ignore-not-found --wait=true > /dev/null
kubectl create namespace "$NS" > /dev/null
# A scaled-to-zero Deployment still counts as usage: demo/web v1.0.0 (120 days old).
kubectl -n "$NS" create deployment web --image="${REG}/demo/web:v1.0.0" --replicas=0 > /dev/null

values="$(mktemp)"
cat > "$values" << EOF
mode: job
image: {repository: ${IMAGE_REPO}, tag: ${TAG}, pullPolicy: Never}
clusters: [{name: kind, inCluster: true}]
providers:
  oci:
    config:
      registries:
        - name: local
          endpoint: ${REG}
          authRef: {authType: anonymous, allowDiscouragedAuth: {reason: e2e throwaway registry}}
          transport: {plainHTTP: {reason: e2e throwaway registry without TLS}}
          discovery: {repositories: [demo/web]}
          usageSources: [{kubernetes: {clusters: [kind]}}]
          safeguards: {minKeep: 1, minAge: 1d, maxDeletePercent: 80}
          DRYRUN
          rules:
            - {id: old, delete: {olderThanDays: 30}}
            - {id: stable, keep: {tags: [stable, latest]}}
EOF

# run_release <dry run line> <apply key>: installs, waits for the Job and
# prints its report (the apply command's JSON on stdout).
run_release() {
  sed "s/DRYRUN/$1/" "$values" > "${values}.run"
  helm uninstall e2e -n "$NS" --wait > /dev/null 2>&1 || true
  helm install e2e charts/tidekeeper -n "$NS" -f "${values}.run" --set "apply.enabled=$2" --wait --timeout 3m > /dev/null
  local job
  job="$(kubectl -n "$NS" get jobs -l app.kubernetes.io/instance=e2e,tidekeeper.io/instance=oci -o name | head -1)"
  kubectl -n "$NS" wait --for=condition=complete --timeout=180s "$job" > /dev/null ||
    { kubectl -n "$NS" logs "$job" --all-containers >&2; die "the run did not complete"; }
  kubectl -n "$NS" logs "$job" -c tidekeeper | grep '^{"schemaVersion"' | tail -1
}

decision() { # <report> <tag>
  jq -r --arg t "$2" '.plan.registries[0].repositories[0].items[] | select(.tags | index($t)) | .decision' <<< "$1"
}

info "release 1: no apply key, a plan"
report="$(run_release "dryRun: false" false)"
[[ "$(decision "$report" v1.0.0)" == blocked-in-use ]] || die "v1.0.0 is used by a Deployment and must be blocked-in-use: $(decision "$report" v1.0.0)"
[[ "$(decision "$report" v1.1.0)" == delete ]] || die "v1.1.0 (60 days, unused) must be planned for deletion: $(decision "$report" v1.1.0)"
curl -fsS "http://${REG}/v2/demo/web/tags/list" | grep -q '"v1.1.0"' || die "a plan deleted something"
blocked="$(jq -r '.plan.registries[0].apply | (.blockedBy // []) + (.missingKeys // []) | join("; ")' <<< "$report")"
[[ "$blocked" == *TIDEKEEPER_APPLY* && "$blocked" != *preflight* ]] || die "only the apply key may block this run, got: ${blocked}"

info "release 2: both keys, apply"
report="$(run_release "dryRun: false" true)"
tags="$(curl -fsS "http://${REG}/v2/demo/web/tags/list")"
grep -q '"v1.1.0"' <<< "$tags" && die "v1.1.0 should have been deleted: $tags"
grep -q '"v1.0.0"' <<< "$tags" || die "v1.0.0 is in use and must survive: $tags"
kubectl -n "$NS" get lease -o name | grep -q tidekeeper- || die "no run Lease in the release namespace"

helm uninstall e2e -n "$NS" --wait > /dev/null
kubectl delete namespace "$NS" --wait=false > /dev/null
go run ./test/integration/seed/cmd/tk-seed -endpoint "$REG" 2> /dev/null # restore demo/web
info "e2e passed: plan blocked the image in use; apply deleted only the old unused one"
