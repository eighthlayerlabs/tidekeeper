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
# purpose, so the demo plans only "main" unless DEMO_REGISTRY says otherwise
# (DEMO_REGISTRY=all plans every registry and then exits 80 because of mirror).
extra=(--registry "${DEMO_REGISTRY:-main}")
[[ "${DEMO_REGISTRY:-}" == "all" ]] && extra=()
# The fixture references these secrets; validation (phase 4) requires them to exist.
export REGISTRY_PASSWORD="${REGISTRY_PASSWORD:-demo-not-a-secret}" MIRROR_TOKEN="${MIRROR_TOKEN:-demo-not-a-secret}"
exec "$bin" plan --config "${DEMO_CONFIG:-$fx/config.yaml}" --inventory-file "$fx/inventory.json" \
  --reference-time "${DEMO_TIME:-2026-12-17T12:00:00Z}" \
  --output-format "$format" --log-format text "${extra[@]}" "$@"
