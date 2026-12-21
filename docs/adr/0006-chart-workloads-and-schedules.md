# 0006. Chart workloads, schedules and usage sharing

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D5, P2); implementer (P4)
- Related: spec 5.11; ADR 0015

## Decision

1. Default: one CronJob per provider instance (all its registries; usage read once; bounded
   concurrency; failures isolated per registry). A registry with its own `schedule` in values
   gets a dedicated CronJob running `--registry <name>`.
2. All schedules live in the values of one release. Unset schedules get a deterministic
   offset derived from a hash of the CronJob name inside a configurable window (Jenkins
   `H`-like), so instances do not fire together.
3. `helm template` fails if two CronJobs manage the same registry; `explain --schedules`
   lists runs and warns about overlaps over the same clusters.
4. Optional `collect` CronJob publishes a shared usage snapshot consumed with `maxAge`; without
   it, per-registry CronJobs recompute usage (accepted cost).
5. Job via `oneshot.enabled`; Pod only for debugging; Deployment only with `run --schedule`,
   1 replica and a Lease (ADR 0015).
6. CronJob defaults: `concurrencyPolicy: Forbid`, `startingDeadlineSeconds`, `backoffLimit`,
   `activeDeadlineSeconds`, history limits.
7. P4: with CronJob the schedule lives in the chart; in the config file it exists only for
   `run --schedule` (Deployment or local daemon mode). Validation rejects a config schedule
   when running as CronJob to avoid two sources of truth.
