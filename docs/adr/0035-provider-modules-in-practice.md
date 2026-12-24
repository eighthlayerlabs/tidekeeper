# 0035. Provider modules in practice: replace directives, all-in-one module, contract tests

- Status: accepted
- Date: 2026-12-22
- Deciders: implementer, reviewed and accepted by the owner on 2026-12-22 (F5; ADR 0029 asked to check `go mod tidy` and `go install` then)
- Related: ADR 0004, 0028, 0029, 0033

## Context

F5 created the first SDK-backed module, `providers/acr`, which imports the core's `internal/`
packages. A nested module must require the root module; the repository is private and has no
tags, so the Go proxy cannot resolve it, and `go mod tidy` does not read `go.work`.

## Decision

1. Each provider module (`providers/<p>/go.mod`) and `allinone/go.mod` requires the project's
   modules at the zero pseudo-version and points them at the working tree with `replace`
   (`../..`, `../providers/<p>`). `go.work` lists every module for builds and tests.
2. Consequently `go install github.com/eighthlayerlabs/tidekeeper/providers/<p>/cmd/…@version`
   is **not supported** (Go refuses `replace` in the installed module). *Superseded by ADR
   0049: release commits outside `main` drop the replaces, so every binary installs.* Binaries ship as release
   assets and images; `tidekeeper-oci` in the root module stays `go install`-able.
3. The all-in-one binary moved to `allinone/cmd/tidekeeper` (ADR 0029 amendment), linking every
   live adapter. `hack/build.sh`, `hack/deps.sh`, `build/Dockerfile` (`PROVIDER=all`) and
   `hack/tk` find main packages in `cmd/`, `providers/<p>/cmd/` and `allinone/cmd/`.
4. Per-module isolation is enforced in three places: `depguard` lists per directory
   (`core`, `oci`, `acr`, `allinone`), `make deps` (`go mod tidy -diff`, registration of
   direct dependencies, core never links a cloud SDK, report per binary), and Dependabot
   groups per module.
5. Contract tests are the `TestContract*` tests of each adapter, run by `make test-contract`
   and in CI. They exercise an in-process fake of the provider API that serves fixtures from
   `test/fixtures/http/<p>/`. Fixtures are sanitized recordings when a sandbox is available;
   otherwise they are synthesized from the provider's published API specification and say so
   in the fixture directory's README.

## Consequences

- Building from a fresh clone works offline once modules are cached; no proxy access to the
  project's own modules is needed.
- Releasing tagged module versions (and dropping the replaces) remains possible later if
  `go install` for provider binaries becomes a requirement.

## Alternatives considered

- **Workspace only, no replace:** `go mod tidy` and Dependabot fail on the nested modules.
- **Pseudo-versions of pushed commits:** needs a public repository or GOPRIVATE plus
  credentials in CI and for every contributor; also makes every core change a two-step update.
- **One module:** links every SDK into every binary, contradicting ADR 0004.
