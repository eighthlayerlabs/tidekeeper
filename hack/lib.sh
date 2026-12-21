#!/usr/bin/env bash
# Shared helpers for hack scripts. Sourced, not executed.
set -euo pipefail

# modules prints the directory of every Go module listed in go.work.
modules() {
  go work edit -json | jq -r '.Use[].DiskPath'
}

# info prints a progress line on stderr.
info() { printf '==> %s\n' "$*" >&2; }

# die prints an error and exits.
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

# require_dev fails when not running inside the development container.
require_dev() {
  [[ "${TK_DEV:-}" == "1" ]] || die "run through 'make', which uses the development container"
}
