#!/usr/bin/env bash
# Chart end-to-end test in the kind cluster "tidekeeper" (refuses any
# non-kind context) against the local registry:3: builds the oci image,
# loads it into kind and installs the chart in each mode (ADR 0045).
#   job:        1. without the apply key, a plan: an old image a Deployment
#                  uses is blocked-in-use, an old unused one is planned;
#               2. with both keys, the old unused image is deleted, the
#                  used one kept, under a run Lease.
#   cronjob:    the CronJob carries the schedule; a run started from it
#               plans like the Job.
#   deployment: with registrySchedules, two Deployments with disjoint
#               selectors; each passes its liveness check, runs only its
#               own registry on its schedule and reports it in its metrics.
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
# The same registry under a second endpoint (validation rejects two
# registries with one endpoint): its address on the kind network.
REG_IP="$(docker inspect -f '{{(index .NetworkSettings.Networks "kind").IPAddress}}' tidekeeper-registry):5000"

# Like the release images: the static binary packaged by
# build/Dockerfile.binary (the dev container's docker has no BuildKit).
info "building ${IMAGE_REPO}/tidekeeper-oci:${TAG} and loading it into kind"
ctxdir=tmp/e2e/image
mkdir -p "$ctxdir"
arch="$(go env GOARCH)"
CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags '-s -w' -o "$ctxdir/$arch/tidekeeper" ./cmd/tidekeeper-oci
cp build/Dockerfile.binary "$ctxdir/Dockerfile"
docker build -q --build-arg TARGETARCH="$arch" -t "${IMAGE_REPO}/tidekeeper-oci:${TAG}" "$ctxdir" > /dev/null
kind load docker-image "${IMAGE_REPO}/tidekeeper-oci:${TAG}" --name "$NAME" > /dev/null

seed() { go run ./test/integration/seed/cmd/tk-seed -endpoint "$REG" 2> /dev/null; }

info "seeding the demo images"
seed
kubectl delete namespace "$NS" --ignore-not-found --wait=true > /dev/null
kubectl create namespace "$NS" > /dev/null
# A scaled-to-zero Deployment still counts as usage: demo/web v1.0.0 (120 days old).
kubectl -n "$NS" create deployment web --image="${REG}/demo/web:v1.0.0" --replicas=0 > /dev/null

# registry <name> <endpoint> <repository>: one registry of the configuration.
registry() {
  cat << EOF
        - name: $1
          endpoint: $2
          authRef: {authType: anonymous, allowDiscouragedAuth: {reason: e2e throwaway registry}}
          transport: {plainHTTP: {reason: e2e throwaway registry without TLS}}
          discovery: {repositories: [$3]}
          usageSources: [{kubernetes: {clusters: [kind]}}]
          safeguards: {minKeep: 1, minAge: 1d, maxDeletePercent: 80}
          dryRun: false
          rules:
            - {id: old, delete: {olderThanDays: 30}}
            - {id: stable, keep: {tags: [stable, latest]}}
EOF
}

# values <mode> [provider settings...]: the chart values for one release.
values() {
  local mode=$1
  shift
  cat << EOF
mode: ${mode}
image: {repository: ${IMAGE_REPO}, tag: ${TAG}, pullPolicy: Never}
clusters: [{name: kind, inCluster: true}]
providers:
  oci:
$(printf '    %s\n' "$@")
    config:
      registries:
$(registry local "$REG" demo/web)
EOF
}

# install <values file> <apply key>
install() {
  helm uninstall e2e -n "$NS" --wait > /dev/null 2>&1 || true
  helm install e2e charts/tidekeeper -n "$NS" -f "$1" --set "apply.enabled=$2" --wait --timeout 3m > /dev/null
}

# job_report <job>: waits for the Job and prints its report (the apply
# command's JSON on stdout).
job_report() {
  kubectl -n "$NS" wait --for=condition=complete --timeout=180s "$1" > /dev/null ||
    { kubectl -n "$NS" logs "$1" --all-containers >&2; die "$1 did not complete"; }
  kubectl -n "$NS" logs "$1" -c tidekeeper | grep '^{"schemaVersion"' | tail -1
}

decision() { # <report> <tag>
  jq -r --arg t "$2" '.plan.registries[0].repositories[0].items[] | select(.tags | index($t)) | .decision' <<< "$1"
}

# check_plan <report>: the decisions of a plan of demo/web, nothing deleted.
check_plan() {
  [[ "$(decision "$1" v1.0.0)" == blocked-in-use ]] || die "v1.0.0 is used by a Deployment and must be blocked-in-use: $(decision "$1" v1.0.0)"
  [[ "$(decision "$1" v1.1.0)" == delete ]] || die "v1.1.0 (60 days, unused) must be planned for deletion: $(decision "$1" v1.1.0)"
  curl -fsS "http://${REG}/v2/demo/web/tags/list" | grep -q '"v1.1.0"' || die "a plan deleted something"
}

values_file="$(mktemp)"

info "job, release 1: no apply key, a plan"
values job > "$values_file"
install "$values_file" false
job="$(kubectl -n "$NS" get jobs -l app.kubernetes.io/instance=e2e,tidekeeper.io/instance=oci -o name | head -1)"
report="$(job_report "$job")"
check_plan "$report"
blocked="$(jq -r '.plan.registries[0].apply | (.blockedBy // []) + (.missingKeys // []) | join("; ")' <<< "$report")"
[[ "$blocked" == *TIDEKEEPER_APPLY* && "$blocked" != *preflight* ]] || die "only the apply key may block this run, got: ${blocked}"

info "job, release 2: both keys, apply"
install "$values_file" true
job="$(kubectl -n "$NS" get jobs -l app.kubernetes.io/instance=e2e,tidekeeper.io/instance=oci -o name | head -1)"
job_report "$job" > /dev/null
tags="$(curl -fsS "http://${REG}/v2/demo/web/tags/list")"
grep -q '"v1.1.0"' <<< "$tags" && die "v1.1.0 should have been deleted: $tags"
grep -q '"v1.0.0"' <<< "$tags" || die "v1.0.0 is in use and must survive: $tags"
kubectl -n "$NS" get lease -o name | grep -q tidekeeper- || die "no run Lease in the release namespace"
seed # restore demo/web

info "cronjob: the schedule, then a run started from the CronJob"
values cronjob 'schedule: "17 3 1 1 *"' > "$values_file"
install "$values_file" false
cronjob="$(kubectl -n "$NS" get cronjobs -l app.kubernetes.io/instance=e2e,tidekeeper.io/instance=oci -o name)"
[[ "$(wc -l <<< "$cronjob")" -eq 1 ]] || die "want one CronJob, got: ${cronjob}"
[[ "$(kubectl -n "$NS" get "$cronjob" -o jsonpath='{.spec.schedule} {.spec.timeZone}')" == "17 3 1 1 * Etc/UTC" ]] ||
  die "CronJob schedule: $(kubectl -n "$NS" get "$cronjob" -o jsonpath='{.spec.schedule} {.spec.timeZone}')"
kubectl -n "$NS" create job e2e-manual --from="$cronjob" > /dev/null
check_plan "$(job_report job/e2e-manual)"

info "deployment: registrySchedules splits the instance into two Deployments"
values deployment 'schedule: "* * * * *"' 'registrySchedules: {api: "* * * * *"}' > "$values_file"
registry api "$REG_IP" demo/api >> "$values_file"
echo "metrics: {enabled: true}" >> "$values_file"
install "$values_file" false
mapfile -t deploys < <(kubectl -n "$NS" get deployments -l app.kubernetes.io/instance=e2e,tidekeeper.io/instance=oci -o name | sort)
[[ "${#deploys[@]}" -eq 2 ]] || die "want two Deployments, got: ${deploys[*]}"
selectors="$(for d in "${deploys[@]}"; do kubectl -n "$NS" get "$d" -o jsonpath='{.spec.selector.matchLabels.tidekeeper\.io/workload}{"\n"}'; done | sort -u)"
[[ "$(wc -l <<< "$selectors")" -eq 2 && -n "$(head -1 <<< "$selectors")" ]] || die "the Deployments' selectors overlap: ${selectors}"
for d in "${deploys[@]}"; do
  want="$(kubectl -n "$NS" get "$d" -o jsonpath='{.metadata.annotations.tidekeeper\.io/registries}')"
  report=""
  for _ in $(seq 1 30); do # the first run starts within a minute
    report="$(kubectl -n "$NS" logs "$d" -c tidekeeper 2> /dev/null | grep '^{"schemaVersion"' | tail -1 || true)"
    [[ -n "$report" ]] && break
    sleep 5
  done
  [[ -n "$report" ]] || { kubectl -n "$NS" logs "$d" -c tidekeeper >&2; die "${d} never ran"; }
  got="$(jq -r '[.registries[].name] | join(",")' <<< "$report")"
  [[ "$got" == "$want" ]] || die "${d} ran ${got}, want only ${want}"
  kubectl -n "$NS" exec "$d" -c tidekeeper -- /usr/local/bin/tidekeeper health --heartbeat-file /tmp/tidekeeper/heartbeat --max-run 2h > /dev/null ||
    die "${d}: the liveness check fails"
  # Its metrics, through its Service (the API server's service proxy).
  metrics="$(kubectl get --raw "/api/v1/namespaces/${NS}/services/${d#deployment.apps/}-metrics:metrics/proxy/metrics")"
  grep -q "^tidekeeper_registry_runs_total{registry=\"${want}\",status=\"not-authorized\"} " <<< "$metrics" ||
    die "${d}: no run of ${want} in its metrics: ${metrics}"
  [[ "$(kubectl -n "$NS" get pods -l tidekeeper.io/workload="$(kubectl -n "$NS" get "$d" -o jsonpath='{.spec.selector.matchLabels.tidekeeper\.io/workload}')" \
    -o jsonpath='{.items[0].status.containerStatuses[0].restartCount}')" == 0 ]] || die "${d} restarted"
done
curl -fsS "http://${REG}/v2/demo/web/tags/list" | grep -q '"v1.1.0"' || die "a plan deleted something"

helm uninstall e2e -n "$NS" --wait > /dev/null
kubectl delete namespace "$NS" --wait=false > /dev/null
seed # restore demo/web
info "e2e passed: job, cronjob and deployment modes; only the old unused image was deleted, with both keys"
