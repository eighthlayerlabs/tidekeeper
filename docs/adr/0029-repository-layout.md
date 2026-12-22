# 0029. Repository layout with nested modules

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec section 9, ADR 0004)

## Decision

```text
go.work
go.mod                         module github.com/eighthlayerlabs/tidekeeper (stdlib + D20 libs)
  internal/...                 core packages (spec section 9)
  internal/providers/oci       generic OCI adapter (stdlib)
  internal/providers/dockerhub, ghcr, harbor, do   REST adapters (stdlib)
  cmd/tidekeeper-oci, -dockerhub, -ghcr, -harbor, -do
providers/acr/go.mod           adapter + cmd/tidekeeper-acr (azidentity)
providers/ecr/go.mod           adapter + cmd/tidekeeper-ecr (aws-sdk-go-v2 subset)
providers/gar/go.mod           adapter + cmd/tidekeeper-gar (golang.org/x/oauth2)
allinone/go.mod                cmd/tidekeeper (imports every adapter)
wizard/go.mod                  cmd/tidekeeper-init (golang.org/x/term)
```

Go's `internal` visibility is path-based, so nested modules under
`github.com/eighthlayerlabs/tidekeeper/` may import the core's `internal/` packages. Provider
modules that need no SDK stay in the root module. Other directories follow spec section 9.

## Amendment (F3, 2026-12-21)

Until the first SDK-backed adapter exists (F5), the all-in-one binary lives in the root module
as `cmd/tidekeeper`: it only needs provider metadata (`internal/providers/spec`) and the core.
It moves to `allinone/` when it starts importing provider SDK modules.

## Amendment (F5, 2026-12-22)

The all-in-one binary now lives in `allinone/cmd/tidekeeper` (module `allinone/`), and the
first SDK-backed module is `providers/acr`. How the modules reference each other: ADR 0035.
