# 0040. Apply execution: fresh plan, intersection, sequential deletion

- Status: accepted
- Date: 2026-12-22
- Deciders: owner (2026-12-22: fresh plan + intersection, sequential deletion, F8 split into
  F8a apply and F8b `run --schedule`); implementer (mechanics)
- Related: ADR 0009, 0010, 0013, 0015, 0016, 0027; spec 5.9 phase 7

## Context

ADR 0010 requires two keys, a reviewed-plan flow and revalidation before each deletion. A
reviewed plan may be hours old: images may have been deployed, retagged or pushed since.

## Decision

1. **`apply` always computes a fresh plan** (phases 1-6, current inventory and usage, real
   clock; `--reference-time` and `--inventory-file` are plan-only). Without both keys
   (`dryRun: false` and `--apply`) the registry is reported `not-authorized` and nothing is
   touched.
2. **`--plan-file`** (phase 7, before any action): the file must hash to its `planHash`, be a
   `plan` of the same provider and configuration hash, and be at most `planMaxAge` old (default
   24 h, at most 7 d) relative to the fresh plan. Otherwise exit 70, nothing touched.
3. **Intersection:** an action runs only if the fresh plan takes it and, with `--plan-file`,
   the reviewed plan took the same action on the same tags. Fresh actions the reviewer did not
   see are `skipped-not-reviewed`; reviewed actions the fresh plan no longer takes (now in use,
   retagged) are `skipped-changed`; digests already gone are `noop`.
4. **Order:** untags, then indexes, then manifests (an index never points to a deleted child
   while it is still pullable); by repository and digest.
5. **Revalidation right before each action:** every tag of the action must still resolve to
   the digest, otherwise `skipped-changed`. Tags pushed onto a digest after the fresh listing
   are not detected; the window is the fresh plan's duration plus the registry's queue (minutes),
   documented.
6. **Sequential deletion per registry**; registries run concurrently up to
   `maxConcurrentRegistries`. The first permission error stops that registry (ADR 0013); other
   errors fail the action only. Signals: no new action starts, the in-flight request has 10 s
   (ADR 0027), remaining actions are `not-run`, exit 91.
7. **Locks:** `flock` locally; in a pod (`POD_NAMESPACE` and `KUBERNETES_SERVICE_HOST` set) the
   Lease of ADR 0015. A Lease that cannot be renewed for its whole duration, or is taken by
   another holder (409), cancels the run's context: no further action starts (`failed`,
   "registry lock lost"). Lock busy: `skipped-locked`.
8. **Exit codes:** 91 interrupted; 90 every registry locked; 0 nothing failed (`applied`,
   `nothing-to-do`, `not-authorized` and some `skipped-locked`); 80 failures and successes; 70
   every non-skipped registry failed, or the reviewed plan was rejected.
9. **Report:** JSON with per-registry status, counts and per-action outcome, the fresh plan
   and both hashes; `--output-format table` prints a summary.

## Consequences

- A reviewer's approval can only narrow what is deleted, never widen it, and a deployment made
  after the review protects its image.
- Verified against `registry:3`: one key deletes nothing; both keys delete exactly the planned
  digests, index first; a retagged and a late image survive a reviewed apply; a tampered plan
  file and a held lock touch nothing. Lease verified against kind.

## Alternatives considered

- Revalidating only digests and tags with the reviewed plan's usage: cheaper, but blind to
  deployments made after the review.
- Concurrent deletion within a registry: faster on very large registries, more pressure on
  provider rate limits, harder to interrupt cleanly. Can be added later behind a setting.
