#!/usr/bin/env bash
# Local OCI registry (distribution/distribution) for integration tests.
source "$(dirname "$0")/lib.sh"
NAME=tidekeeper-registry
IMAGE=registry:3.1.4@sha256:5899cc96578f6bebce9d7cf8a910ced5f15b42ca5914544d2552ba8e89cfb92a
case "${1:?up|down}" in
  up)
    docker rm -f "$NAME" > /dev/null 2>&1 || true
    docker run -d --name "$NAME" -p 127.0.0.1:5000:5000 \
      -e REGISTRY_STORAGE_DELETE_ENABLED=true "$IMAGE" > /dev/null
    info "registry running on 127.0.0.1:5000 (container ${NAME})"
    ;;
  down) docker rm -f "$NAME" > /dev/null 2>&1 || true; info "registry removed" ;;
  *) die "usage: registry.sh up|down" ;;
esac
