# Monitoring

tidekeeper's metrics (ADR 0051) need the chart's Deployment mode with metrics on:

```yaml
mode: deployment
metrics:
  enabled: true
  serviceMonitor: {enabled: true, labels: {release: prometheus}}
```

- [`prometheus-rules.yaml`](prometheus-rules.yaml): alerts for a registry not cleaned for 36
  hours, a failing registry, failed deletions, an invalid configuration and a metrics endpoint
  that is down.
- [`grafana-dashboard.json`](grafana-dashboard.json): time since the last successful run per
  registry, runs and actions by result, planned deletions and reclaimable space. Import it and
  pick your Prometheus data source.

The metrics are listed in [ADR 0051](../../docs/adr/0051-prometheus-metrics.md) and in
`tidekeeper run --help` (`--metrics-addr`).
