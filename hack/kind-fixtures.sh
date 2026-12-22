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
kubectl apply -f test/usage/testdata/extra-kinds.yaml > /dev/null
kubectl wait --for condition=established --timeout=60s crd/widgets.test.tidekeeper.dev > /dev/null
kubectl apply -f test/usage/testdata/widget.yaml > /dev/null
# Helm history: revision 1 uses helm:v1, the latest revision helm:v2 (only
# the history still references v1).
helm uninstall tidekeeper-test -n tidekeeper-helm > /dev/null 2>&1 || true
helm install tidekeeper-test test/usage/testdata/helmchart -n tidekeeper-helm > /dev/null
helm upgrade tidekeeper-test test/usage/testdata/helmchart -n tidekeeper-helm --set image=tidekeeper-registry:5000/kindusage/helm:v2 > /dev/null
# Wait until the revision 1 ReplicaSet is garbage-collected.
for _ in $(seq 1 60); do
  [ "$(kubectl get rs -n tidekeeper-helm -l app=helm-web -o name | wc -l)" -le 1 ] && break
  sleep 1
done
for sa in collector no-permissions helm-collector; do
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
