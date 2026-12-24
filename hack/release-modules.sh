#!/usr/bin/env bash
# Tag the nested Go modules of a release so that every binary installs with
#   go install github.com/eighthlayerlabs/tidekeeper/<module>/cmd/<binary>@vX.Y.Z
# (ADR 0049). main keeps its replace directives and go.work; a release
# gets two commits that are not on any branch, reachable from their tags:
#   1. providers/<p>/go.mod requires the root module at vX.Y.Z, without
#      replace (go mod tidy); tagged providers/<p>/vX.Y.Z;
#   2. allinone/go.mod requires the root and provider modules at vX.Y.Z;
#      tagged allinone/vX.Y.Z.
# Then every binary is installed with go install @vX.Y.Z, from an empty
# module cache for the project's modules, to prove it.
#
#   hack/release-modules.sh vX.Y.Z --push   the release workflow: run on the
#                                           checked-out tag, pushes the tags
#   hack/release-modules.sh --dry-run       a scratch clone; the project's
#                                           GitHub URL is redirected to it
source "$(dirname "$0")/lib.sh"
require_dev

MODULE=github.com/eighthlayerlabs/tidekeeper
URL="https://${MODULE}"
mode="${2:-}"
version="${1:-}"
if [[ "$version" == --dry-run ]]; then
  mode=--dry-run
  version=v0.0.0-dryrun.1
fi
[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || die "usage: $0 vX.Y.Z --push | $0 --dry-run"
[[ "$mode" == --push || "$mode" == --dry-run ]] || die "usage: $0 vX.Y.Z --push | $0 --dry-run"

# The project's modules come straight from the repository (no proxy, no
# checksum database: the versions are new); everything else as usual.
export GOWORK=off GOFLAGS=-mod=mod GOPRIVATE="$MODULE"
git config --global --add safe.directory '*'

work="$PWD"
if [[ "$mode" == --dry-run ]]; then
  work="$(mktemp -d)/repo"
  git clone -q --no-local "$PWD" "$work"
  cd "$work"
  git -c user.name=dry-run -c user.email=dry-run@example.invalid tag "$version"
  # Every fetch of the project's URL reads the scratch clone instead.
  export GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0="url.file://${work}.insteadOf" GIT_CONFIG_VALUE_0="$URL"
  # An empty module cache: the project's modules can only come from the
  # clone. Third-party modules are read from the shared cache, as a proxy.
  proxy="file://$(go env GOMODCACHE)/cache/download"
  GOMODCACHE="$(mktemp -d)"
  export GOMODCACHE GOPROXY="${proxy},https://proxy.golang.org" GOFLAGS="-mod=mod -modcacherw"
else
  [[ "$(git rev-parse HEAD)" == "$(git rev-parse "${version}^{commit}")" ]] || die "check out $version first"
fi

commit() {
  git add -A -- "$@"
  git -c user.name="tidekeeper release" -c user.email="release@tidekeeper.invalid" \
    commit -q -m "chore(release): pin the nested modules to ${version}" -m "Not on any branch: reachable from the module tags (ADR 0049)."
}

push_tags() {
  [[ "$mode" == --push ]] || return 0
  git push -q origin "$@"
}

git switch -q --detach
providers=()
for d in providers/*/; do providers+=("${d%/}"); done

info "providers: require ${MODULE}@${version}, no replace"
for p in "${providers[@]}"; do
  (cd "$p" && go mod edit -dropreplace="$MODULE" -require="${MODULE}@${version}" && go mod tidy)
done
commit "${providers[@]/%//go.mod}" "${providers[@]/%//go.sum}"
tags=()
for p in "${providers[@]}"; do
  git tag "$p/$version"
  tags+=("refs/tags/$p/$version")
done
push_tags "${tags[@]}"

info "allinone: require the released modules, no replace"
edits=(-dropreplace="$MODULE" -require="${MODULE}@${version}")
for p in "${providers[@]}"; do
  edits+=(-dropreplace="${MODULE}/$p" -require="${MODULE}/$p@${version}")
done
(cd allinone && go mod edit "${edits[@]}" && go mod tidy)
commit allinone/go.mod allinone/go.sum
git tag "allinone/$version"
push_tags "refs/tags/allinone/$version"

info "go install every binary @${version}"
bin="$(mktemp -d)"
unset GOFLAGS
for d in cmd/tidekeeper-* providers/*/cmd/tidekeeper-* allinone/cmd/tidekeeper; do
  GOBIN="$bin" go install "${MODULE}/${d}@${version}"
done
ls "$bin"
[[ "$(find "$bin" -type f | wc -l)" -eq "$(ls -d cmd/tidekeeper-* providers/*/cmd/tidekeeper-* allinone/cmd/tidekeeper | wc -l)" ]] ||
  die "some binaries were not installed"
"$bin/tidekeeper" version
info "every binary installs with go install @${version}"
