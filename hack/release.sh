#!/usr/bin/env bash
# Release build, in full, signed with a throwaway key (make release-dry-run)
# or, in the release workflow, the real assets (signed keylessly there).
#   dist/<binary>_<version>_<os>_<arch>.tar.gz  every binary x linux/darwin x amd64/arm64
#   dist/<archive>.spdx.json                    SBOM per archive (syft)
#   dist/SHA256SUMS (+ .sigstore.json)          checksums, signed
#   dist/tidekeeper-<version>.tgz               the chart
#   images tidekeeper-<provider>:<version>      pushed to the local registry, signed, scanned
# Usage (through make): make registry-up release-dry-run [VERSION=x.y.z]
# PUBLISH=1 (the release workflow) stops after the checksums: the workflow
# signs keylessly and builds multi-arch images from dist/images/.
source "$(dirname "$0")/lib.sh"
require_dev

VERSION="${VERSION:-0.0.0-dryrun}"
COMMIT="$(git rev-parse --short=12 HEAD 2> /dev/null || echo unknown)"
DATE="$(git log -1 --format=%cI 2> /dev/null || date -u +%FT%TZ)"
DIST=dist
KEYDIR=tmp/release-key
REGISTRY="${TK_REGISTRY:-localhost:5000}"
PLATFORMS=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64)
LDFLAGS="-s -w -X github.com/eighthlayerlabs/tidekeeper/internal/buildinfo.version=${VERSION} -X github.com/eighthlayerlabs/tidekeeper/internal/buildinfo.commit=${COMMIT} -X github.com/eighthlayerlabs/tidekeeper/internal/buildinfo.date=${DATE}"

rm -rf "$DIST" && mkdir -p "$DIST" "$KEYDIR"
git config --global --add safe.directory "$PWD" 2> /dev/null || true

# binaries: name, module directory, package.
binaries() {
  local d
  for d in cmd/tidekeeper-*; do echo "$(basename "$d") . ./$d"; done
  for d in providers/*/cmd/tidekeeper-*; do echo "$(basename "$d") $(dirname "$(dirname "$d")") ./cmd/$(basename "$d")"; done
  echo "tidekeeper allinone ./cmd/tidekeeper"
}

info "building binaries ${VERSION} for ${PLATFORMS[*]}"
while read -r name mod pkg; do
  for p in "${PLATFORMS[@]}"; do
    os="${p%/*}" arch="${p#*/}" stage="$(mktemp -d)"
    (cd "$mod" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" GOFLAGS=-mod=readonly \
      go build -trimpath -ldflags "$LDFLAGS" -o "$stage/$name" "$pkg")
    cp LICENSE README.md "$stage/"
    archive="${name}_${VERSION}_${os}_${arch}.tar.gz"
    tar -C "$stage" --sort=name --owner=0 --group=0 --mtime="$DATE" -czf "$DIST/$archive" "$name" LICENSE README.md
    if [[ "$os" == linux && "$name" != tidekeeper-init ]]; then
      mkdir -p "$DIST/images/$name/$arch" && cp "$stage/$name" "$DIST/images/$name/$arch/tidekeeper"
    fi
    rm -rf "$stage"
  done
done < <(binaries)

info "SBOMs (syft, SPDX JSON)"
for a in "$DIST"/*.tar.gz; do
  syft -q "file:${a}" -o "spdx-json=${a%.tar.gz}.spdx.json" 2> /dev/null ||
    syft -q "$a" -o "spdx-json=${a%.tar.gz}.spdx.json"
done

info "chart"
helm package charts/tidekeeper --version "$VERSION" --app-version "$VERSION" -d "$DIST" > /dev/null

(cd "$DIST" && sha256sum -- *.tar.gz *.spdx.json "tidekeeper-${VERSION}.tgz" > SHA256SUMS)
if [[ "${PUBLISH:-}" == 1 ]]; then
  info "dist/ ready for the release workflow"
  exit 0
fi

# A throwaway key: the dry run proves signing and verification end to end;
# the release workflow signs keylessly with the workflow identity instead.
if [[ ! -f "$KEYDIR/cosign.key" ]]; then
  (cd "$KEYDIR" && COSIGN_PASSWORD="" cosign generate-key-pair > /dev/null 2>&1)
fi
export COSIGN_PASSWORD=""
info "signing SHA256SUMS with the test key and verifying it"
cosign sign-blob --yes --key "$KEYDIR/cosign.key" --use-signing-config=false --tlog-upload=false \
  --bundle "$DIST/SHA256SUMS.sigstore.json" "$DIST/SHA256SUMS" > /dev/null 2>&1
cosign verify-blob --key "$KEYDIR/cosign.pub" --insecure-ignore-tlog=true \
  --bundle "$DIST/SHA256SUMS.sigstore.json" "$DIST/SHA256SUMS" > /dev/null 2>&1 ||
  die "signature of SHA256SUMS does not verify"
tampered="$(mktemp)"
{ cat "$DIST/SHA256SUMS"; echo "0000  forged.tar.gz"; } > "$tampered"
if cosign verify-blob --key "$KEYDIR/cosign.pub" --insecure-ignore-tlog=true \
  --bundle "$DIST/SHA256SUMS.sigstore.json" "$tampered" > /dev/null 2>&1; then
  die "a tampered SHA256SUMS verified: the check proves nothing"
fi
(cd "$DIST" && sha256sum -c --quiet SHA256SUMS) || die "checksums do not match"

# Images: one per provider binary plus the all-in-one, for the build
# machine's architecture (multi-arch images are assembled in the release
# workflow, which has BuildKit), pushed to the local registry, signed with
# the test key, verified and scanned (no HIGH or CRITICAL findings).
arch="$(go env GOARCH)"
curl -fsS -o /dev/null "http://${REGISTRY}/v2/" || die "no registry at ${REGISTRY}: run 'make registry-up' first"
for dir in "$DIST"/images/*; do
  name="$(basename "$dir")" provider="${name#tidekeeper-}"
  [[ "$name" == tidekeeper ]] && provider=all
  ref="${REGISTRY}/tidekeeper-release/${name}:${VERSION}"
  docker build -q -f build/Dockerfile.binary --build-arg TARGETARCH="$arch" --build-arg PROVIDER="$provider" \
    --build-arg VERSION="$VERSION" -t "$ref" "$dir" > /dev/null 2>&1 || die "image ${name} did not build"
  info "image ${name}: push, sign, verify, scan"
  docker push -q "$ref" > /dev/null
  digest="$(docker inspect --format '{{index .RepoDigests 0}}' "$ref")"
  cosign sign --yes --key "$KEYDIR/cosign.key" --use-signing-config=false --tlog-upload=false --allow-http-registry --allow-insecure-registry "$digest" > /dev/null 2>&1 ||
    die "signing ${digest} failed"
  cosign verify --key "$KEYDIR/cosign.pub" --insecure-ignore-tlog=true --allow-http-registry --allow-insecure-registry "$digest" > /dev/null 2>&1 ||
    die "signature of ${digest} does not verify"
  trivy image --quiet --severity HIGH,CRITICAL --exit-code 1 "$ref" > /dev/null || die "${ref} has HIGH or CRITICAL vulnerabilities"
done

info "dist/: $(find "$DIST" -name '*.tar.gz' | wc -l) archives, $(find "$DIST" -name '*.spdx.json' | wc -l) SBOMs, chart, SHA256SUMS (signed and verified); images signed, verified and scanned"
