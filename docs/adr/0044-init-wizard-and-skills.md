# 0044. The init wizard and the agent skills (D22)

- Status: accepted
- Date: 2026-12-24
- Deciders: owner (spec 5.12, R1, "do everything left without asking", 2026-12-24); implementer
  (shape of D22, mechanics)
- Related: ADR 0004, 0016, 0028, 0031, 0032

## Context

Spec 5.12 asks for an assistant that writes a valid configuration, explains authentication from
the same source as `docs/auth/`, validates before writing, is extensible per provider and
authType, has a non-interactive answer-file mode, and keeps its dependencies out of the runtime
binaries. R1 (ADR 0032) proposed agent skills built on the same content; their shape was left
as D22 for F10.

## Decision

1. **`internal/wizard`, standard library only.** A plain line-based dialogue (numbered choices,
   defaults in brackets, answers re-asked until valid) instead of a TUI library: no new
   dependency, and it works in any terminal, over SSH and in CI logs. `golang.org/x/term`
   (forecast in `docs/dependencies.md`) turned out unnecessary.
2. **Binaries:** `tidekeeper-init`, and `tidekeeper init` in the all-in-one binary through
   `cli.Binary.Extra`. `internal/cli` does not import the wizard, and `make deps` fails if any
   provider binary links `internal/wizard` or the embedded docs.
3. **One source for authentication steps.** `docs/embed.go` embeds `docs/auth/`; the steps file
   is the chosen guide plus the secrets the configuration references and the verify commands.
   A test fails if any provider authType lacks a guide.
4. **Questions follow validation.** Parameters, user name and secret roles come from
   `validate.AuthNeeds`; providers and authTypes add the rest through `wizard.Register`
   (Docker Hub's organization or user name). Endpoints and repositories are checked with the
   provider's own rules as they are typed.
5. **Plain-terms retention.** Delete: older than N days, not pulled for N days (only where
   pulls are recorded), untagged. Keep: N newest, exact tags, prefixes, N semver per major. At
   least one delete criterion is required. Anything richer is edited by hand afterwards.
6. **Validate before writing.** Phases 1-4 run on the rendered file next to its destination;
   referenced environment variables and files count as present, since the wizard never sees
   secrets. A failing configuration is not written; existing files are kept unless `-force`.
7. **The disclaimer** (ADR 0031) is shown before anything is generated, and heads the steps.
8. **D22, agent skills:** `skills/` with `tidekeeper-setup`, `tidekeeper-auth`,
   `tidekeeper-rules` and `tidekeeper-troubleshoot` (Agent Skills format). They interview, point
   at `docs/auth/`, `docs/guides/` and `examples/` instead of copying them, produce answer files
   that `tidekeeper-init` validates and turns into a configuration, never handle secret
   values, and never run `apply` or `run`. Their example answer files run in `make test-wizard`.
9. **Chart values** (spec 5.12, optional) are generated once the chart exists (F11).

## Consequences

- `make test-wizard` generates and validates a configuration for every provider from
  `test/fixtures/wizard/`, scripts two interviews, and checks the skills' examples.
- ADR 0032 becomes accepted with this shape.
