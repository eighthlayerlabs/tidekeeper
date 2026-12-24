#!/usr/bin/env bash
# Regenerate every generated document: docs/reference/ (configuration
# schema and CLI), the chart's values.schema.json and README.md.
# Usage (through make): make docs [CHECK=1 fails when anything changed]
source "$(dirname "$0")/lib.sh"
require_dev

go run ./hack/docgen
"$(dirname "$0")/chart.sh" schema
"$(dirname "$0")/chart.sh" docs
if [[ "${CHECK:-}" == 1 ]]; then
  git config --global --add safe.directory "$PWD" 2> /dev/null || true
  git diff --exit-code --stat -- docs/reference charts/tidekeeper/values.schema.json charts/tidekeeper/README.md ||
    die "generated documents are outdated: run 'make docs' and commit them"
  [[ -z "$(git status --porcelain -- docs/reference)" ]] || die "new generated documents: run 'make docs' and commit them"
fi
info "reference documents regenerated"
