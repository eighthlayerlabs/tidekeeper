#!/usr/bin/env bash
# Run an arbitrary command in the development container: hack/dev.sh go test ./...
set -euo pipefail
exec docker run --rm -i -v "$PWD":/src -w /src \
  -v tidekeeper-gomod:/go/pkg/mod -v tidekeeper-gocache:/root/.cache/go-build \
  -e TK_DEV=1 tidekeeper-dev:local "$@"
