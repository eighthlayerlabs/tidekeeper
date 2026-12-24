# 0049. `go install` for every binary

- Status: accepted
- Date: 2026-12-24
- Deciders: owner ("do everything you propose", 2026-12-24); implementer (mechanics)
- Related: ADR 0004, 0021, 0029, 0035 (supersedes its item 2)

## Context

ADR 0035 kept `replace` directives in the nested modules (`providers/<p>`, `allinone`) so they
build from the working tree, and accepted that `go install …@version` works only for the
binaries of the root module: Go refuses a module with `replace` directives. The release
workflow tagged the nested modules on the release commit, whose `go.mod` files still require
the root module at the zero pseudo-version, so those tags could not be installed either. The
first release, v0.1.0, would have fixed that shape for every later version.

## Decision

1. `main` does not change: the nested modules keep their `replace` directives and `go.work`,
   so development, CI and Dependabot work as before.
2. Each release gets two commits that are on no branch and are reachable only from their tags
   (`hack/release-modules.sh`, `make release-modules`):
   - from tag `vX.Y.Z`, each `providers/<p>/go.mod` requires the root module at `vX.Y.Z`,
     without `replace` (`go mod tidy`), and is tagged `providers/<p>/vX.Y.Z`;
   - on top of it, `allinone/go.mod` requires the root and provider modules at `vX.Y.Z` and
     is tagged `allinone/vX.Y.Z`.
3. The project's modules are fetched straight from the repository (`GOPRIVATE`), because the
   versions are brand new; the public checksum database records them on first use.
4. The release workflow pushes those tags and then installs every binary with
   `go install …@vX.Y.Z`; a failure fails the release. `make release-modules` without
   `PUSH=1` does the same on a scratch clone, with the project's GitHub URL redirected to it,
   and an empty module cache for the project's modules.

## Consequences

- `go install github.com/eighthlayerlabs/tidekeeper/<module>/cmd/<binary>@vX.Y.Z` works for
  every binary: `cmd/tidekeeper-*` and `providers/<p>/cmd/tidekeeper-<p>` and
  `allinone/cmd/tidekeeper`.
- The `go.mod` of a nested module at its tag differs from the one on `main` (no `replace`,
  real versions). `git show providers/acr/vX.Y.Z` shows the release commit.
- Go does not allow moving a module tag once published (checksum database): a failed release
  after the tags are pushed needs a new version.
