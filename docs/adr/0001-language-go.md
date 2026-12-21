# 0001. Implementation language: Go

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D0)

## Context

The tool must ship as small static binaries for linux/amd64, linux/arm64, darwin/arm64 and
darwin/amd64 (`CGO_ENABLED=0`), talk to Kubernetes and six cloud registries, and keep the
dependency surface minimal.

## Decision

Go, with the latest stable toolchain at F1 time pinned in `build/Dockerfile.dev` and `go.mod`
(`go` and `toolchain` directives).

## Consequences

- Trivial cross-compilation and static linking; a broad standard library (net/http, TLS,
  encoding/json, log/slog, flag, embed, crypto) keeps third-party modules to identity flows,
  YAML and JSON Schema.
- `govulncheck` gives reachability-aware vulnerability analysis per binary.
- Official SDKs exist for every provider identity flow we need.

## Alternatives considered

- Rust: smaller binaries, but no official Azure SDK with ACR support, larger crate trees
  (async runtime, TLS, serde) and a smaller contributor pool in this niche.
- Python: cannot produce static binaries (violates constraint 5).
