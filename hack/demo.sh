#!/usr/bin/env bash
# Offline demo: build tidekeeper-oci and plan the sample fixtures.
# Usage: demo.sh [table|markdown|json] [extra plan flags...]
source "$(dirname "$0")/lib.sh"
require_dev
format="${1:-table}"; shift || true
"$(dirname "$0")/build.sh" oci >/dev/null
bin="bin/$(go env GOOS)_$(go env GOARCH)/tidekeeper-oci"
fx="${DEMO_FIXTURES:-test/fixtures/plan}"
# The sample config has a second registry ("mirror") with no inventory on
# purpose; the default demo plans only "main" so it exits 0.
extra=()
[[ -z "${DEMO_CONFIG:-}" ]] && extra=(--registry main)
exec "$bin" plan --config "${DEMO_CONFIG:-$fx/config.yaml}" --inventory-file "$fx/inventory.json" \
  --usage-file "$fx/usage.json" --reference-time "${DEMO_TIME:-2026-12-17T12:00:00Z}" \
  --output-format "$format" --log-format text "${extra[@]}" "$@"
