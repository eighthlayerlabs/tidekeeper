#!/usr/bin/env bash
# Record the documentation GIFs with VHS (docs/demos/README.md).
# Usage (through make): make registry-up demos [DEMO=name]
source "$(dirname "$0")/lib.sh"
require_dev

# VHS v2.0.1 (MIT), pinned by digest. Never linked into tidekeeper.
VHS_IMAGE="ghcr.io/charmbracelet/vhs@sha256:fa3ee7d3a83ff04336b62cb9071ba81ad6a8ef3f55942d15b3d3cc40252b961c"
ep=localhost:5000
out=tmp/demos

[[ -n "${TK_HOST_SRC:-}" ]] || die "TK_HOST_SRC unset: run through 'make demos'"
curl -fsS -o /dev/null "http://${ep}/v2/" || die "no registry at ${ep}: run 'make registry-up' first"

info "preparing the harbor in ${out}"
rm -rf "$out" && mkdir -p "$out/bin" "$out/harbor/snapshots"
CGO_ENABLED=0 go build -trimpath -o "$out/bin/tidekeeper-oci" ./cmd/tidekeeper-oci
CGO_ENABLED=0 go build -trimpath -o "$out/bin/tk-seed" ./test/integration/seed/cmd/tk-seed
cp docs/demos/harbor/* "$out/harbor/"
"$out/bin/tk-seed" -endpoint "$ep" 2> /dev/null

digest() { # repo tag -> manifest digest
  curl -fsSI -H "Accept: application/vnd.oci.image.manifest.v1+json" "http://${ep}/v2/$1/manifests/$2" |
    tr -d '\r' | awk -F': ' 'tolower($1)=="docker-content-digest"{print $2}'
}
# snapshot name repo:tag... -> a usage snapshot of prod-eu referencing them
snapshot() {
  local refs=() img repo tag
  for img in "${@:2}"; do
    repo=${img%:*} tag=${img##*:}
    refs+=("$(jq -nc --arg r "$repo" --arg d "$(digest "$repo" "$tag")" --arg n "${repo#demo/}" \
      '{registry:"localhost:5000",repository:$r,digest:$d,workload:{cluster:"prod-eu",namespace:"shop",kind:"Deployment",name:$n,container:$n}}')")
  done
  jq -n --arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" --argjson refs "[$(IFS=,; echo "${refs[*]}")]" \
    '{version:1,source:"prod-eu",collectedAt:$at,complete:true,references:$refs}' > "$out/harbor/snapshots/$1.json"
}
snapshot prod demo/web:v1.0.0
snapshot prod-rollback demo/web:v1.0.0 demo/api:main-101

# push needs the kind cluster of `make kind-up` (fixtures in tmp/kind).
kind_ready() {
  [[ -f tmp/kind/admin.kubeconfig ]] || return 1
  local ctx
  ctx="$(KUBECONFIG=tmp/kind/admin.kubeconfig kubectl config current-context 2> /dev/null)" || return 1
  [[ "$ctx" == kind-* ]] || die "context '${ctx}' is not a kind context; refusing"
}
if kind_ready; then
  mkdir -p "$out/harbor/kind"
  cp tmp/kind/ca.pem tmp/kind/collector.token "$out/harbor/kind/"
  KUBECONFIG=tmp/kind/admin.kubeconfig kubectl apply -f docs/demos/harbor/k8s-prod.yaml > /dev/null
fi

tapes=("${DEMO:-}")
if [[ -z "${DEMO:-}" ]]; then
  tapes=(quickstart validate explain apply)
  if kind_ready; then tapes+=(push); else info "kind cluster not found: skipping push (make kind-up)"; fi
fi
for t in "${tapes[@]}"; do
  info "recording docs/assets/demos/${t}.gif"
  docker run --rm --network container:tidekeeper-registry -v "${TK_HOST_SRC}":/vhs -w /vhs \
    "$VHS_IMAGE" "docs/demos/${t}.tape" > /dev/null
done
ls -l docs/assets/demos/
