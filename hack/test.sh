#!/usr/bin/env bash
# Test suites. Usage: test.sh <unit|race|fuzz|contract|integration|harbor|usage|e2e|chart|security|wizard|all>
source "$(dirname "$0")/lib.sh"
require_dev

# go_test runs `go test` with the given arguments in every module.
go_test() {
  local m
  for m in $(modules); do
    info "go test ${m} $*"
    (cd "$m" && go test "$@" ./...)
  done
}

# fuzz runs each Fuzz target found in the repository for FUZZTIME.
fuzz() {
  local found=0 file pkg target
  while IFS=: read -r file target; do
    found=1
    pkg="./$(dirname "$file")"
    info "fuzz ${pkg} ${target} (${FUZZTIME:-10s})"
    go test -run '^$' -fuzz "^${target}\$" -fuzztime "${FUZZTIME:-10s}" "$pkg"
  done < <(grep -rhoE --include='*_test.go' '^func (Fuzz[A-Za-z0-9_]+)' . -H | sed -E 's/:func /:/')
  [[ $found == 1 ]] || info "no fuzz targets yet"
}

# integration runs the tests tagged "integration" against the local registry
# (make registry-up). TK_REGISTRY overrides the endpoint.
integration() {
  local ep="${TK_REGISTRY:-localhost:5000}"
  curl -fsS -o /dev/null "http://${ep}/v2/" || die "no registry at ${ep}: run 'make registry-up' first"
  info "integration tests against ${ep}"
  TK_REGISTRY="$ep" go test -count=1 -tags integration ./test/integration/...
}

# harbor runs the tests tagged "harbor" against the local Harbor (make
# harbor-up), from inside its nginx container's network.
harbor() {
  local ep="${TK_HARBOR:-localhost:8080}"
  curl -fsS -o /dev/null "http://${ep}/api/v2.0/health" || die "no Harbor at ${ep}: run 'make harbor-up' first"
  [[ -n "${TK_HARBOR_ADMIN_PASSWORD:-}" ]] || die "TK_HARBOR_ADMIN_PASSWORD is not set (make test-harbor reads tmp/harbor/admin.password)"
  info "Harbor adapter tests against ${ep}"
  TK_HARBOR="$ep" go test -count=1 -tags harbor ./test/harbor/...
}

# security runs secret scanning on the working tree and security-tagged tests.
security() {
  info "gitleaks (working tree)"
  gitleaks dir --no-banner --redact .
  if compgen -G "test/security/*_test.go" > /dev/null; then
    go test -tags security ./test/security/...
  else
    info "no security-tagged tests yet (test/security, F2+)"
  fi
}

case "${1:?suite required}" in
  unit)        go_test -count=1 ;;
  race)        CGO_ENABLED=1 go_test -count=1 -race ;;
  fuzz)        fuzz ;;
  security)    security ;;
  contract)    go_test -count=1 -run '^TestContract' ;;
  integration) integration ;;
  harbor)      harbor ;;
  usage)       "$(dirname "$0")/kind-fixtures.sh" && TK_KIND_DIR="$PWD/tmp/kind" go test -count=1 -tags usage ./test/usage/... ;;
  e2e)         exec "$(dirname "$0")/pending.sh" F11 test-e2e ;;
  chart)       exec "$(dirname "$0")/pending.sh" F11 test-chart ;;
  wizard)      go test -count=1 ./internal/wizard/... ./internal/cli/ -run 'Interview|Provider|Refusal|Guide|Extra|Skill' ;;
  all)         go_test -count=1; fuzz; security ;;
  *)           die "unknown suite $1" ;;
esac
