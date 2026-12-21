#!/usr/bin/env bash
# Seed the local registry with a demo scenario and plan it with tidekeeper-oci.
# Usage (through make): make registry-up run-local [FORMAT=table|json|markdown]
source "$(dirname "$0")/lib.sh"
require_dev

ep="${TK_REGISTRY:-localhost:5000}"
curl -fsS -o /dev/null "http://${ep}/v2/" || die "no registry at ${ep}: run 'make registry-up' first"
go run ./test/integration/seed/cmd/tk-seed -endpoint "$ep"
info "tidekeeper-oci plan --config examples/oci/valid/local-registry.yaml"
go run ./cmd/tidekeeper-oci plan --config examples/oci/valid/local-registry.yaml \
  --output-format "${FORMAT:-table}" --log-format text
