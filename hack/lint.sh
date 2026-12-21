#!/usr/bin/env bash
# Run every linter. Fails on the first linter that reports problems.
source "$(dirname "$0")/lib.sh"
require_dev

for m in $(modules); do
  info "golangci-lint ${m}"
  (cd "$m" && golangci-lint run ./...)
done

info "hadolint"
hadolint build/Dockerfile build/Dockerfile.dev

info "yamllint"
yamllint -s .

info "actionlint"
actionlint

info "markdownlint"
markdownlint-cli2

if [[ -d charts ]]; then
  for c in charts/*/; do info "helm lint ${c}"; helm lint "$c"; done
fi
