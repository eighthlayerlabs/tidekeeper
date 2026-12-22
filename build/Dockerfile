# syntax=docker/dockerfile:1
# Release image for one provider binary: `docker build --build-arg PROVIDER=oci`
# (PROVIDER=all builds the all-in-one binary). Main packages live in cmd/
# (root module), providers/<p>/cmd/ or allinone/cmd/ (ADR 0029, 0035).
# The final stage contains only the static binary, CA certificates and tzdata
# from distroless (no shell, no package manager) and runs as nonroot.
ARG GO_IMAGE=golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c
ARG RUNTIME_IMAGE=gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

FROM --platform=$BUILDPLATFORM ${GO_IMAGE} AS build
ARG PROVIDER=oci
ARG VERSION=dev
ARG COMMIT=
ARG DATE=
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY . .
SHELL ["/bin/bash", "-o", "pipefail", "-c"]
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    pkg="./cmd/tidekeeper-${PROVIDER}"; \
    [ -d "$pkg" ] || pkg="./providers/${PROVIDER}/cmd/tidekeeper-${PROVIDER}"; \
    [ "${PROVIDER}" != all ] || pkg=./allinone/cmd/tidekeeper; \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOFLAGS=-mod=readonly \
    go build -trimpath \
      -ldflags "-s -w -X github.com/eighthlayerlabs/tidekeeper/internal/buildinfo.version=${VERSION} -X github.com/eighthlayerlabs/tidekeeper/internal/buildinfo.commit=${COMMIT} -X github.com/eighthlayerlabs/tidekeeper/internal/buildinfo.date=${DATE}" \
      -o /out/tidekeeper "$pkg"

FROM ${RUNTIME_IMAGE}
ARG PROVIDER=oci
LABEL org.opencontainers.image.source="https://github.com/eighthlayerlabs/tidekeeper" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.title="tidekeeper-${PROVIDER}"
COPY --from=build /out/tidekeeper /usr/local/bin/tidekeeper
# 65532 is the distroless "nonroot" user; numeric so Kubernetes can verify runAsNonRoot.
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/tidekeeper"]
