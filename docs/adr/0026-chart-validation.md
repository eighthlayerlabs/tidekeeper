# 0026. Validation inside the Helm chart

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec P5), owner input (render-time errors)

## Context

Helm cannot run the binary at render time, cannot see the runtime environment (phase 4
credentials) and JSON Schema cannot express every semantic rule. Helm can, however, abort
rendering with `fail` and print computed text in `NOTES.txt`.

## Decision

1. `values.schema.json` generated from the binary's embedded config schema (structure, types).
2. `templates/_validate.tpl` replicates the simple static semantic checks: duplicate registry
   names, two CronJobs for one registry, missing acknowledgement reasons, regex compilation via
   `regexMatch`, `protectedTags` vs explicit delete lists. Errors use `fail`; warnings are listed
   in `NOTES.txt`; `validation.warningsAsErrors` makes warnings fatal.
3. A pre-install/pre-upgrade hook Job runs `tidekeeper validate` (blocks the release on error)
   and an initContainer repeats it on every run.
4. Parity: `test/fixtures/conflicts/` is run against the Go validator and `helm template`
   (helm-unittest); CI fails if errors or warnings differ.

## Consequences

Users are told that phase 4 and the dynamic analysis only happen at run time, and are advised
to run `tidekeeper validate` on their values in CI.
