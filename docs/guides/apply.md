# Applying a plan

`apply` is the only command that deletes. It needs two keys (ADR 0010):

- **Policy key:** `dryRun: false` for the registry in the configuration.
- **Deployment key:** `--apply` or `TIDEKEEPER_APPLY=true`.

Without either key, `apply` reports `not-authorized` with the missing key and deletes nothing.

![A reviewed plan applied with two keys; an image rolled back to during the review is skipped](../assets/demos/apply.gif)

## Reviewed flow (recommended)

```sh
tidekeeper-oci plan  --config tidekeeper.yaml --output-file plan.json
# review plan.json (or --output-format table)
tidekeeper-oci apply --config tidekeeper.yaml --apply --plan-file plan.json
```

`apply` always computes a fresh plan with the current inventory and usage, and deletes only
what **both** plans delete on the same tags (ADR 0040):

![Two keys, a reviewed plan and a fresh plan: only the overlap is deleted](../assets/illustrations/two-keys.gif)

| Situation since the review | Outcome |
|---|---|
| Unchanged | `deleted` / `untagged` |
| Image now in use, retagged, or kept by a rule | `skipped-changed` |
| New deletion the reviewer did not see | `skipped-not-reviewed` |
| Already gone | `noop` |

The plan file is rejected (exit 70, nothing touched) if it was modified, comes from another
configuration or provider, or is older than `planMaxAge` (default `24h`, at most `7d`).

Without `--plan-file`, `apply` deletes what its own fresh plan decides: use this for unattended
runs whose policy was reviewed in advance.

## During the run

- Untags first, then indexes, then manifests, then signatures and SBOMs (only once their image
  is gone, ADR 0048); one at a time per registry.
- Right before each action, its tags are resolved again: a tag that moved or no longer exists
  skips the action (`skipped-changed`); a registry that cannot answer fails it (`failed`, see
  [exit codes](#exit-codes)), and the next run tries again.
- The first permission error stops that registry; other registries continue.
- One run per registry: a local file lock, or a Kubernetes Lease when running in a pod. A busy
  lock gives `skipped-locked` (exit 90 if every registry was skipped).

![One Lease per registry: the holder deletes, a second run is skipped](../assets/illustrations/lease.gif)

- SIGINT/SIGTERM: no new deletion starts, the current request gets 10 s, the report is written
  with `interrupted: true`, exit 91. The next run simply recomputes.

![A signal mid-apply: the deletion in flight finishes, the rest are not run, exit 91](../assets/illustrations/signals.gif)

## Report

JSON by default (`--pretty` to indent, `--output-file` to write a file), or
`--output-format table` for a summary. It includes the fresh plan, its hash, the reviewed plan's
hash and the outcome of every action.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Nothing failed (including registries without both keys or with nothing to do) |
| 70 | Reviewed plan rejected, or every registry failed |
| 80 | Some registries failed, others succeeded |
| 90 | Every registry skipped: lock held |
| 91 | Interrupted by a signal |
