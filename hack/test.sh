#!/usr/bin/env bash
# Test suites. Usage: test.sh <unit|race|fuzz|contract|integration|usage|e2e|chart|security|wizard|all>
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
  contract)    exec "$(dirname "$0")/pending.sh" F5 test-contract ;;
  integration) exec "$(dirname "$0")/pending.sh" F4 test-integration ;;
  usage)       exec "$(dirname "$0")/pending.sh" F7 test-usage ;;
  e2e)         exec "$(dirname "$0")/pending.sh" F11 test-e2e ;;
  chart)       exec "$(dirname "$0")/pending.sh" F11 test-chart ;;
  wizard)      exec "$(dirname "$0")/pending.sh" F10 test-wizard ;;
  all)         go_test -count=1; fuzz; security ;;
  *)           die "unknown suite $1" ;;
esac
