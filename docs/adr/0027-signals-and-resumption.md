# 0027. Signals, graceful shutdown and resumption

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec P15)

## Decision

1. SIGTERM/SIGINT cancel the run context. No new deletion starts; the in-flight request may
   finish within 10 s; the partial report is written with `interrupted: true` and per-action
   status; the Lease is released; exit code 91.
2. Resumption needs no state: the next run recomputes the plan. Deleted digests are simply
   absent; retried deletions returning 404/MANIFEST_UNKNOWN are `noop` successes.
3. The chart sets `terminationGracePeriodSeconds: 30` (> shutdown budget). In Deployment mode
   (`run --schedule`) a restart mid-apply relies on the Lease expiring (60 s) before the next
   holder takes over.
