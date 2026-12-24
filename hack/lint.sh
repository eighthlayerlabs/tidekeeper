#!/usr/bin/env bash
# Run every linter. Fails on the first linter that reports problems.
source "$(dirname "$0")/lib.sh"
require_dev

for m in $(modules); do
  info "golangci-lint ${m}"
  (cd "$m" && golangci-lint run ./...)
done

info "no compiled binaries tracked by git"
bins="$(git ls-files -z | xargs -0 file --mime-type | grep -E 'application/(x-executable|x-mach-binary|x-sharedlib|x-pie-executable)' || true)"
[[ -z "$bins" ]] || die "binaries must not be committed (OpenSSF Scorecard: Binary-Artifacts):
${bins}"

info "hadolint"
hadolint build/Dockerfile build/Dockerfile.dev

info "yamllint"
yamllint -s .

info "release images share one pinned base"
[[ "$(sed -n 's/^ARG RUNTIME_IMAGE=//p' build/Dockerfile)" == "$(sed -n 's/^ARG RUNTIME_IMAGE=//p' build/Dockerfile.binary)" ]] ||
  die "build/Dockerfile and build/Dockerfile.binary pin different RUNTIME_IMAGE values"

info "actionlint"
actionlint
actionlint examples/ci/*.yml # workflows users copy

info "markdownlint"
markdownlint-cli2

# helm lint --strict runs in make test-chart.
