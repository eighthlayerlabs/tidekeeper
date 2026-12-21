# 0004. One binary per provider, an all-in-one binary, and one Go module per adapter

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D3)
- Related: spec 3.5, 3.11, 6.4; ADR 0020, 0028, 0029

## Context

Measured prototypes (linux/amd64, `CGO_ENABLED=0 -trimpath -ldflags='-s -w'`, Go 1.26.3,
2026-12-17): stdlib only 6.2 MB/0 modules; ACR (azidentity + net/http) 8.5 MB/12; ECR
(aws-sdk-go-v2 config + ecr) 9.3 MB/15; GAR official SDK 16.2 MB/33 vs x/oauth2/google + REST
6.6 MB/2; godo 7.3 MB/6; client-go 25.9 MB/35; everything in one binary 49.9 MB/96.

## Decision

1. Binaries: `tidekeeper-acr`, `-ecr`, `-gar` (incl. gcr.io), `-dockerhub`, `-do`, `-harbor`
   (Harbor and OVHcloud), `-ghcr`, `-oci`; each manages N registries over the shared core.
2. An all-in-one `tidekeeper` binary and image, documented for local/CI convenience. The chart
   defaults to per-provider images.
3. Provider SDKs are used **only for identity/credentials and request signing**. Listing and
   deletion use the OCI Distribution API or the provider REST API over net/http, unless the
   provider documentation proves an SDK call is required (e.g. ECR `BatchDeleteImage`, signed
   with SigV4 via the SDK).
   Owner decision (2026-12-17): the ACR token exchange is an identity flow, so it uses the
   official `azcontainerregistry` package (beta, pinned) for authentication only.
4. One Go module per provider adapter, composed with `go.work`, so each binary has its own
   `go.mod`/`go.sum`, govulncheck scope and Dependabot group.

## Consequences

- A CVE in one cloud SDK only affects that provider's binary and the all-in-one.
- Credentials and identity code of other clouds are not present in a provider image.
- Release matrix: 9 binaries x 4 platforms; images for linux only.
