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

# VHS v2.0.1 (MIT), pinned by digest: terminal recordings (hack/demos.sh) and,
# through its ffmpeg with librsvg, the animated diagrams (hack/illustrations.sh).
# Never linked into tidekeeper.
VHS_IMAGE="ghcr.io/charmbracelet/vhs@sha256:fa3ee7d3a83ff04336b62cb9071ba81ad6a8ef3f55942d15b3d3cc40252b961c"
