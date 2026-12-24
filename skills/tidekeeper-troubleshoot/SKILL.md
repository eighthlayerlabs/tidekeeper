---
name: tidekeeper-troubleshoot
description: Read tidekeeper output (validate, preflight, plan, apply reports and JSON logs) and explain what failed, why an image was kept or deleted, and what to change. Use when tidekeeper exits non-zero, a plan looks wrong, or the user asks why an image was or was not deleted.
---

# Troubleshoot tidekeeper

Ask for the command, its exit code and its output (JSON or table). Logs never contain secrets,
but ask the user to check before pasting.

## Exit codes

| Code | Meaning | Look at |
|---|---|---|
| 10-50 | Validation phase 1-5 failed (input, schema, semantics, credentials, coherence) | the failing check's `path` and `message` in the report; fix the file, rerun `validate` |
| 60 | Preflight failed for every registry | the `check` code: `dns`, `tcp`, `tls`, `credentials`, `clock`, `repository`, `delete-permission`; then `docs/auth/<provider>/<authType>.md`, "Typical errors" |
| 70 | Apply safety (phase 7) failed | the reason in the report: keys missing (`dryRun`, `--apply`), stale reviewed plan, safeguards |
| 80 | Some registries failed or were blocked | the per-registry `status` and `reason` |
| 90 | Every registry skipped: a lock is held | another run is in progress (`docs/guides/apply.md`) |
| 91 | Interrupted by a signal | rerun; nothing half-done is left |

Source: `docs/adr/0016-exit-codes.md` (the reference for codes not listed here).

## Why an image was kept or deleted

- Every item of `plan` (JSON) carries its `decision`, the deciding `reason` and the `votes` of
  each rule; `--output-format table --verbose` shows them per image.
- `tidekeeper explain --config <file>` prints the effective configuration (which setting comes
  from where). With `--inventory-file <inventory.json> --digest <sha256:…>` it explains one
  manifest's decision; get the inventory with `tidekeeper inventory`.
- Decisions: `blocked-in-use` (a workload uses it), `protected` (protected tags or references,
  the provider's immutability, an index child, a referrer of a kept image, an artifact type not
  listed in `artifactTypes`), `skipped-safeguard` (minAge, minKeep,
  maxDeletePercent), `unknown-usage` (a cluster could not be read: fail-closed),
  `skipped-unsupported` (the provider cannot do it, such as untag on GHCR), `keep`, `delete`,
  `untag`. They are explained in `docs/guides/concepts.md`. In an apply report, a referrer whose
  image still exists is `skipped-changed` ("subject … still exists"): it goes on a later run.
- Unknown dates never match date rules (ADR 0034). On ECR, indexes have no pull date. ACR, GAR, GHCR and
  DigitalOcean record no pulls at all.

## Never

Do not suggest `dryRun: false`, `--apply`, `allowDeletingInUse` or turning safeguards off to make
a problem go away. If deleting is the real goal, send the user to `docs/guides/apply.md` and
let them decide after reviewing a plan.
