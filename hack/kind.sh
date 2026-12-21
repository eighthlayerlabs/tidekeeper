#!/usr/bin/env bash
# kind cluster for usage and E2E tests. Refuses to touch non-kind contexts.
source "$(dirname "$0")/lib.sh"
NAME=tidekeeper
case "${1:?up|down}" in
  up)   kind create cluster --name "$NAME" --wait 120s ;;
  down) kind delete cluster --name "$NAME" ;;
  *)    die "usage: kind.sh up|down" ;;
esac
ctx="$(kubectl config current-context 2>/dev/null || true)"
[[ "$1" == down || "$ctx" == kind-* ]] || die "current kubectl context '${ctx}' is not a kind context"
