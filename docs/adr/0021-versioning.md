# 0021. Versioning across components

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec D21, P8)

## Decision

1. release-please in manifest mode with the `linked-versions` plugin: binaries, images, chart
   `version` and chart `appVersion` share one version. The config schema `version` evolves
   independently (major bumps only on breaking config changes).
2. One `CHANGELOG.md` with Conventional Commit scopes (`acr`, `chart`, `policy`…) as sections.
3. Each nested Go module is tagged with its path prefix (`providers/acr/vX.Y.Z`) at the same
   version, so `go install` resolves without replace directives. To be validated by
   `make release-dry-run` in F12; if release-please cannot emit those tags, a release workflow
   step adds them.

## Consequences

A chart change alone bumps the binaries' version (empty release notes for them). This is
accepted: the chart embeds the config schema and must match the binary that validates it.
