#!/usr/bin/env bash
# Build static binaries. Usage: build.sh <provider> | build.sh --all
source "$(dirname "$0")/lib.sh"
require_dev

PLATFORMS=(linux/amd64 linux/arm64 darwin/arm64 darwin/amd64)
PKG=github.com/eighthlayerlabs/tidekeeper/internal/buildinfo
VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
COMMIT="${COMMIT:-$(git rev-parse --verify -q HEAD 2>/dev/null || true)}"
LDFLAGS="-s -w -X ${PKG}.version=${VERSION} -X ${PKG}.commit=${COMMIT}"

# package_for maps a provider name to its main package (ADR 0029).
package_for() {
  local candidates
  case "$1" in
    all)  candidates=(./allinone/cmd/tidekeeper) ;;
    init) candidates=(./wizard/cmd/tidekeeper-init) ;;
    *)    candidates=("./cmd/tidekeeper-$1" "./providers/$1/cmd/tidekeeper-$1") ;;
  esac
  local dir
  for dir in "${candidates[@]}"; do
    [[ -d "$dir" ]] && { echo "$dir"; return; }
  done
  die "unknown or not yet implemented provider '$1'"
}

# build_one builds one provider for one GOOS/GOARCH into bin/<os>_<arch>/.
build_one() {
  local provider="$1" goos="$2" goarch="$3" pkg out name
  pkg="$(package_for "$provider")"
  name="$(basename "$pkg")"
  out="bin/${goos}_${goarch}/${name}"
  info "build ${name} ${goos}/${goarch}"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath -ldflags "$LDFLAGS" -o "$out" "$pkg"
}

# providers lists every buildable main package name.
providers() {
  find cmd providers allinone wizard -maxdepth 4 -type d -path '*cmd/tidekeeper*' 2>/dev/null \
    | xargs -n1 basename | sed -e 's/^tidekeeper-//' -e 's/^tidekeeper$/all/' | sort -u
}

if [[ "${1:-}" == "--all" ]]; then
  for p in $(providers); do
    for plat in "${PLATFORMS[@]}"; do build_one "$p" "${plat%/*}" "${plat#*/}"; done
  done
else
  build_one "${1:?provider required}" "$(go env GOOS)" "$(go env GOARCH)"
fi
