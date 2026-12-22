#!/usr/bin/env bash
# Prepare the kind cluster "tidekeeper" for cluster tests: collector RBAC,
# two ServiceAccounts (read-only collector, no permissions), short-lived
# tokens and the cluster CA in tmp/kind/. Refuses any non-kind context.
source "$(dirname "$0")/lib.sh"
require_dev
NAME=tidekeeper
OUT=tmp/kind
mkdir -p "$OUT"
kind get clusters | grep -qx "$NAME" || die "kind cluster '${NAME}' not found: run 'make kind-up' first"
kind get kubeconfig --name "$NAME" --internal > "$OUT/admin.kubeconfig"
chmod 600 "$OUT/admin.kubeconfig"
export KUBECONFIG="$OUT/admin.kubeconfig"
ctx="$(kubectl config current-context)"
[[ "$ctx" == kind-* ]] || die "context '${ctx}' is not a kind context; refusing"
kubectl apply -f test/usage/testdata/collector-rbac.yaml > /dev/null
# Pod and Job templates are immutable: recreate them so manifest changes apply.
if kubectl get namespace tidekeeper-usage > /dev/null 2>&1; then
  kubectl -n tidekeeper-usage delete jobs,pods --all --wait=true > /dev/null
fi
kubectl apply -f test/usage/testdata/workloads.yaml > /dev/null
for sa in collector no-permissions; do
  kubectl -n tidekeeper-test create token "$sa" --duration 1h > "$OUT/$sa.token"
  chmod 600 "$OUT/$sa.token"
done
kubectl config view --raw --minify -o jsonpath='{.clusters[0].cluster.certificate-authority-data}' | base64 -d > "$OUT/ca.pem"
kubectl config view --raw --minify -o jsonpath='{.clusters[0].cluster.server}' > "$OUT/server"
# Let the cluster tests reach the local registry too, by name.
if docker inspect tidekeeper-registry > /dev/null 2>&1; then
  docker network connect kind tidekeeper-registry 2> /dev/null || true
fi
info "kind fixtures in ${OUT} (server $(cat "$OUT/server"))"
