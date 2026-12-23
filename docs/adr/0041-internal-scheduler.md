# 0041. Internal scheduler: `run --schedule`

- Status: accepted
- Date: 2026-12-23
- Deciders: owner (ADR 0006 P4, ADR 0020, F8 split into F8a/F8b on 2026-12-22); implementer
  (mechanics)
- Related: ADR 0006, 0010, 0015, 0017, 0020, 0027, 0040

## Context

CronJob is the main mode (ADR 0006). A Deployment, or a local daemon, needs tidekeeper to keep
its own time: `run --schedule`.

## Decision

1. **`run`** applies on a cron schedule: each run is exactly `apply` (two keys, fresh plan,
   locks, revalidation; without both keys, a plan). `--plan-file`, `--inventory-file` and
   `--reference-time` are not accepted: a reviewed plan cannot be repeated.
2. **Schedule source:** `--schedule` or the file's top-level `schedule`, never both (usage
   error). Validation rejects `schedule` in the file when `TIDEKEEPER_WORKLOAD=cronjob`
   (set by the chart): a CronJob's schedule lives in the chart values.
3. **Cron dialect** (own parser, ADR 0020): five fields with lists, ranges, steps and month and
   weekday names; Sunday is 0 or 7; when both day fields are restricted a day matching either
   runs; `@yearly`, `@annually`, `@monthly`, `@weekly`, `@daily`, `@midnight`, `@hourly`; an
   optional `CRON_TZ=<IANA zone>` prefix, UTC otherwise (tzdata embedded). `@reboot`, `@every`
   and seconds are rejected; so is an expression that never fires.
4. **Daylight saving:** fields match the zone's wall clock. A wall time repeated when clocks go
   back fires once; one skipped when they go forward fires at the shifted instant.
5. **One run at a time:** fire times that pass during a run are skipped and logged, never
   queued. The Lease or flock of each registry still applies (ADR 0015).
6. **Fresh configuration per run:** the file is read and validated again before each run, so an
   updated ConfigMap applies without a restart; an invalid file skips that run (logged, its exit
   code reported) and the scheduler keeps going. At start, an invalid file stops it.
7. **Signals:** while waiting, exit 0; during a run, the run stops as ADR 0027 describes and its
   exit code (91) is returned.
8. **Output:** each run writes its report like `apply` (one JSON document per line on stdout, or
   `--output-file` overwritten per run); logs say when the next run is due.

## Consequences

- Verified with a fake clock (fire times, skipped runs, signals) and with the real timer against
  `registry:3` (a run on the minute, SIGTERM while waiting exits 0).
- Liveness for the Deployment arrives with the chart (F11).

## Alternatives considered

- A cron library: rejected in ADR 0020 (dependency for ~200 lines).
- Queueing missed runs: a backlog of deletions after a long run helps nobody; the next run
  replans anyway.
