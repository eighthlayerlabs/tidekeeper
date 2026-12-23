#!/usr/bin/env bash
# List what the local test registry holds: repository, tag, digest, kind and
# creation date. Usage (through make): make registry-ls [REPO=prefix]
source "$(dirname "$0")/lib.sh"
require_dev

ep="${TK_REGISTRY:-localhost:5000}"
curl -fsS -o /dev/null "http://${ep}/v2/" || die "no registry at ${ep}: run 'make registry-up' first"
accept="application/vnd.oci.image.index.v1+json,application/vnd.oci.image.manifest.v1+json,application/vnd.docker.distribution.manifest.v2+json,application/vnd.docker.distribution.manifest.list.v2+json"

printf '%-34s %-16s %-19s %-9s %s\n' REPOSITORY TAG DIGEST KIND CREATED
curl -fsS "http://${ep}/v2/_catalog?n=1000" | jq -r '.repositories[]' | grep "^${REPO:-}" | while read -r repo; do
  curl -fsS "http://${ep}/v2/${repo}/tags/list" | jq -r '.tags // [] | .[]' | sort | while read -r tag; do
    manifest="$(curl -fsS -H "Accept: ${accept}" "http://${ep}/v2/${repo}/manifests/${tag}")"
    digest="$(printf '%s' "$manifest" | sha256sum | cut -c1-12)"
    kind=image created=-
    if [[ "$(jq -r '.manifests // empty | length' <<< "$manifest")" != "" ]]; then
      kind=index
    elif [[ "$(jq -r '.artifactType // empty' <<< "$manifest")" != "" ]]; then
      kind=artifact
    else
      config="$(jq -r '.config.digest' <<< "$manifest")"
      created="$(curl -fsS "http://${ep}/v2/${repo}/blobs/${config}" | jq -r '.created // "-"' 2> /dev/null || echo -)"
    fi
    printf '%-34s %-16s sha256:%-12s %-9s %s\n' "$repo" "$tag" "$digest" "$kind" "$created"
  done
done
