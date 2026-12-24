# Scheduling

| Mode | Who keeps time | Use it when |
|---|---|---|
| CronJob (main mode) | Kubernetes; the schedule lives in the chart values | almost always |
| Job | nobody: one run | a one-off cleanup |
| Deployment + `run --schedule` | tidekeeper (1 replica, Lease) | a CronJob is not an option |
| Local daemon: `run --schedule` | tidekeeper (flock) | a VM or a workstation |

![run fires on the cron, one run at a time, reading the configuration again each time](../assets/illustrations/schedule.gif)

## `run`

```sh
tidekeeper-oci run --config tidekeeper.yaml --schedule "*/30 * * * *"           # plans only
tidekeeper-oci run --config tidekeeper.yaml --schedule "@daily" --apply         # applies
tidekeeper-oci run --config tidekeeper.yaml   # with `schedule:` in the file instead
```

Each run is exactly `apply` (ADR 0040): a fresh plan, both keys, locks and revalidation. Without
both keys it plans. The schedule comes from `--schedule` or the file's `schedule`, never both;
in a CronJob the file must not carry one (the chart sets `TIDEKEEPER_WORKLOAD=cronjob` and
validation fails otherwise).

- **One run at a time.** If a run outlasts the next fire time, that fire time is skipped and
  logged; runs never overlap or queue.
- **Fresh configuration.** The file is read and validated before every run: an updated
  ConfigMap applies without a restart, and an invalid one skips that run only.
- **Stopping.** A signal while waiting exits 0; during a run, the run stops cleanly first
  (exit 91).

## In Kubernetes

The [chart](../../charts/tidekeeper/README.md) holds every schedule. An instance without one gets
a fixed minute and hour derived from its name inside `schedules.window`, so instances do not
fire together; a registry in `registrySchedules` gets its own CronJob. To see when everything
runs and what overlaps:

```sh
helm template tidekeeper ./charts/tidekeeper -f values.yaml | tidekeeper explain --schedules - --output-format table
```

It lists the next runs of each CronJob (or scheduler Deployment), fails (exit 30) when one
registry is managed by two workloads, and warns when two runs over the same cluster start less
than 30 minutes apart during the next week.

In `deployment` mode the chart runs `run --heartbeat-file /tmp/tidekeeper/heartbeat`; its
liveness probe is `tidekeeper health --heartbeat-file … --max-run 2h`, which fails when the
scheduler stops writing the file or a run lasts longer than `deployment.maxRun`.

## Cron expressions

Five fields: minute, hour, day of month, month, day of week.

| Example | Fires |
|---|---|
| `*/15 * * * *` | every 15 minutes |
| `0 3 * * *` | at 03:00 every day |
| `0 9 * * mon-fri` | at 09:00 on weekdays |
| `30 2 1 * *` | at 02:30 on the first of the month |
| `@daily`, `@hourly`, `@weekly`, `@monthly`, `@yearly` | the usual shortcuts |
| `CRON_TZ=Europe/Madrid 0 3 * * *` | at 03:00 Madrid time |

Lists (`1,15`), ranges (`1-5`), steps (`*/10`, `5-50/5`) and names (`jan`, `mon`) work; Sunday
is `0` or `7`. When both day fields are set, a day matching either fires. Times are UTC unless
`CRON_TZ=` names a zone. Across daylight-saving changes a wall time fires once: a repeated hour
does not fire twice, a skipped one fires at the shifted instant. `@reboot`, `@every` and
seconds are not supported. Details: ADR 0041.
