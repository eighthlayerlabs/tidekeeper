#!/usr/bin/env bash
# A second local OCI registry for the integration suite: Zot, which (unlike
# registry:3) implements the referrers API. make zot-up test-zot runs the
# same tests as make test-integration against it.
source "$(dirname "$0")/lib.sh"
NAME=tidekeeper-zot
# Zot v2.1.24 (Apache-2.0), multi-arch index, pinned by digest.
IMAGE=ghcr.io/project-zot/zot:v2.1.24@sha256:d8e106547699efc16c0267d7ff29efd7b17d93ecfc8c3b4d76437c2a690d9030
DIR=tmp/zot
case "${1:?up|down}" in
  up)
    docker rm -f "$NAME" > /dev/null 2>&1 || true
    mkdir -p "$DIR"
    # No extensions (the default image scans CVEs, which downloads a
    # database) and no garbage collection, so tests are deterministic.
    cat > "$DIR/config.json" << 'JSON'
{
  "storage": {"rootDirectory": "/var/lib/registry", "gc": false, "dedupe": false},
  "http": {"address": "0.0.0.0", "port": "5000", "compat": ["docker2s2"]},
  "log": {"level": "warn"}
}
JSON
    docker run -d --name "$NAME" -p 127.0.0.1:5001:5000 \
      -v "${TK_HOST_SRC:-$PWD}/$DIR/config.json:/etc/zot/config.json:ro" "$IMAGE" > /dev/null
    sleep 2
    [[ "$(docker inspect -f '{{.State.Running}}' "$NAME")" == true ]] || { docker logs "$NAME" >&2; die "zot did not start"; }
    info "zot running on 127.0.0.1:5001 (container ${NAME})"
    ;;
  down) docker rm -f "$NAME" > /dev/null 2>&1 || true; info "zot removed" ;;
  *) die "usage: zot.sh up|down" ;;
esac
