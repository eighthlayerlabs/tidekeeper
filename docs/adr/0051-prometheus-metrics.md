# 0051. Prometheus metrics

- Status: accepted
- Date: 2026-12-28
- Deciders: owner ("do everything you propose", 2026-12-24); implementer (mechanics)
- Related: ADR 0006, 0016, 0020, 0041, 0045

## Context

A long-lived `run --schedule` (the chart's Deployment mode) had a liveness check and logs, but
nothing to alert on: a registry whose runs keep failing, or that has not been cleaned for days,
was only visible by reading logs.

## Decision

1. `run --metrics-addr <addr>` serves `GET /metrics` in the Prometheus text exposition format
   (0.0.4), written by `internal/metrics` with the standard library only (no client library,
   ADR 0020). Nothing else listens; the server has read and write timeouts.
2. Metrics:
   - `tidekeeper_runs_total{result}` (ok, partial, failed, invalid-config, locked, interrupted),
     `tidekeeper_last_run_timestamp_seconds`, `…_duration_seconds`, `…_exit_code`,
     `tidekeeper_build_info{version, go_version}`;
   - per registry: `tidekeeper_registry_runs_total{registry, status}`,
     `tidekeeper_registry_last_success_timestamp_seconds{registry}` (applied, nothing to do, or
     not authorized: the run worked), `tidekeeper_registry_actions_total{registry, outcome}`,
     `tidekeeper_registry_planned_actions{registry, decision}` and
     `tidekeeper_registry_reclaimable_bytes{registry}` from the last plan.
   - Labels are registry names and fixed values only, never repositories, tags or digests:
     bounded cardinality.
3. The chart's `metrics` values: Deployment mode only (validation rejects the others, whose runs
   end before a scrape); a Service per Deployment; an optional ServiceMonitor; with
   `networkPolicy`, ingress to the metrics port only, from `metrics.networkPolicyFrom`.
4. Examples: alert rules and a Grafana dashboard in `examples/monitoring/`.

## Consequences

- "Not cleaned for N hours" is one expression on
  `tidekeeper_registry_last_success_timestamp_seconds`.
- CronJob and Job modes keep relying on the Job status and logs.
- `make test-e2e` reads each Deployment's metrics through its Service.
