# 0010. Apply authorization: two keys and reviewed plans

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D9, P1)
- Related: spec 5.10, validation phases 5 and 7

## Decision

1. Deleting requires both keys: `dryRun: false` in the registry scope (policy author) and
   `--apply` / `TIDEKEEPER_APPLY=true` (deployer; the chart sets it only with
   `apply.enabled: true`). Missing either → plan; the report names the missing key.
2. Reviewed flow: `plan --output-file plan.json` → human review → `apply --plan-file plan.json`.
   The plan hash (canonical JSON, SHA-256) and config hash must match; plans older than
   `planMaxAge` (default 24h) are rejected; every digest is revalidated before deletion and
   skipped (`skipped-changed`) if its tags, digest or usage changed.
3. No third mode. The automatic in-cluster approval gate (ConfigMap + approved-hash annotation)
   is deferred to v1.x on demand.
