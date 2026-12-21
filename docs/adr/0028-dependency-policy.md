# 0028. Dependency policy

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec 6.4, P16)

## Decision

1. Standard library first; no dependencies for trivial utilities (`internal/x`).
2. Every direct dependency documented in `docs/dependencies.md`; CI fails otherwise.
3. Alert threshold N = 20: any change that raises a binary's transitive module count above 20,
   or adds more than 5 modules at once, must be called out in the PR and to the owner.
4. No vendoring: `go.sum` + `go mod verify` + `GOFLAGS=-mod=readonly` + default Go module proxy
   and checksum database; `go mod tidy` must produce no diff. Rationale: vendoring adds large
   diffs without improving integrity over the checksum database.
5. Per-module `depguard` allowlists; the core module may import only stdlib and the D20
   libraries; provider SDKs only inside their provider module; `x/term` only in the wizard.
6. `make deps` writes `docs/deps-report.md` (direct deps, transitive count, size, govulncheck)
   per binary; committed so PRs show the diff.
