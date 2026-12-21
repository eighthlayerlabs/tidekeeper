#!/usr/bin/env bash
# Reachability-aware Go vulnerability scan plus a filesystem scan with Trivy.
source "$(dirname "$0")/lib.sh"
require_dev

for m in $(modules); do
  info "govulncheck ${m}"
  (cd "$m" && govulncheck ./...)
done

info "trivy filesystem (HIGH, CRITICAL)"
trivy fs --quiet --ignorefile .trivyignore.yaml --scanners vuln,misconfig --severity HIGH,CRITICAL --exit-code 1 \
  --skip-dirs bin --skip-dirs dist .
