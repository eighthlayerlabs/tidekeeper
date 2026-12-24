# 0045. The Helm chart, `explain --schedules` and liveness

- Status: accepted
- Date: 2026-12-24
- Deciders: owner (spec 5.11, ADR 0006, 0015, 0025, 0026, "do everything left without asking",
  2026-12-24); implementer (mechanics)
- Related: ADR 0005, 0006, 0007, 0010, 0015, 0025, 0026, 0041

## Context

Spec 5.11 asks for one chart for every provider, with CronJob as the main mode, Job and
Deployment as alternatives, per-provider identity, read-only RBAC plus a Lease Role, optional
NetworkPolicy, existing secrets and ExternalSecret, a restrictive security context, a values
schema derived from the binary's, validation in the chart and before every run, and generated
documentation. ADR 0041 left the Deployment's liveness and `explain --schedules` to this phase.

## Decision

1. **`charts/tidekeeper`, no subcharts.** `providers.<name>` is an instance: its own
   ServiceAccount (identity annotations per instance), ConfigMap and workload; `provider`
   defaults to the key. The image is `<repository>/tidekeeper-<provider>` (DigitalOcean:
   `tidekeeper-do`), pinnable by digest.
2. **Modes:** `cronjob` (default; `concurrencyPolicy: Forbid`, deadlines, history limits),
   `job` (one run, named after the configuration's hash so a changed configuration runs again),
   `deployment` (`run --schedule`, one replica, `Recreate`). A debugging Pod is not templated:
   `kubectl debug` or a `job` serve that purpose.
3. **Schedules live in the chart** (ADR 0006): an empty `schedule` becomes a fixed minute and
   hour from `adler32sum` of the workload name inside `schedules.window`. A registry in
   `registrySchedules` gets its own workload and ConfigMap and is removed from the instance's
   main configuration, so two workloads never manage one registry by construction; no
   `--exclude-registry` flag was needed. Each workload carries `tidekeeper.io/registries` and
   `tidekeeper.io/clusters` annotations.
4. **`explain --schedules <manifests>`** reads `helm template` output instead of re-implementing
   the chart's hashing: next runs per workload, a registry managed twice (exit 30), and runs over
   a shared cluster less than 30 minutes apart during the next week (warnings).
5. **Clusters once** (ADR 0025): `values.clusters` is injected into every configuration; a
   `clusters` or `schedule` key inside a provider configuration fails the render.
6. **RBAC:** a ClusterRole with `get` and `list` on namespaces, pods, deployments, replicasets,
   statefulsets, daemonsets, jobs and cronjobs (preflight checks both verbs and refuses to apply
   on incomplete usage; the e2e test caught a narrower first draft), `rbac.extraRules` for
   custom kinds, and a namespaced Role with `get, create, update` on Leases, the only write
   permission (ADR 0015). Helm release history (ADR 0007) stays opt-in through
   `rbac.extraRules` and a separate collector, as that ADR prescribes.
7. **Validation:** `values.schema.json` is generated (`make chart-schema`) by embedding
   `schema/config.v1.schema.json` under `$defs.config` with its references rewritten; CI fails
   when it is stale. `_validate.tpl` repeats the static checks (duplicate names, one registry in
   two configurations, regexes with `mustRegexMatch`, clusters or schedules in a
   configuration). A pre-install/pre-upgrade hook Job validates the release's configuration
   without a ServiceAccount token, and an initContainer validates before every run. Parity with
   the Go validator runs over `test/fixtures/conflicts`, and every configuration the chart
   renders from `ci/` must pass phases 1-4.
8. **Pods:** non-root (65532), read-only root filesystem, no capabilities, seccomp
   `RuntimeDefault`; `/tmp` is an `emptyDir` (state and heartbeat). `TIDEKEEPER_WORKLOAD`,
   `POD_NAME` and `POD_NAMESPACE` are set; `TIDEKEEPER_APPLY=true` only with `apply.enabled`.
9. **Liveness** (ADR 0041): `run --heartbeat-file` rewrites a small JSON file every 30 seconds
   with its state; `tidekeeper health` fails when the file is stale or a run outlasts
   `--max-run`. The exec probe runs the binary itself (the image has no shell).
10. **NetworkPolicy** (opt-in) allows DNS, the API server CIDRs and the registry CIDRs: policies
    cannot match host names. **ExternalSecret** objects are created from `externalSecrets`.
11. **Tests:** `make test-chart` (schema and README up to date, `helm lint --strict`,
    `helm-unittest`, `kubeconform`, parity); `make test-e2e` installs the chart in kind against
    registry:3 and checks that a plan blocks an image a Deployment uses and that apply deletes
    only the old unused one (Job mode); since 2026-12-24 it also checks the CronJob mode (the
    schedule, and a run started from it) and the Deployment mode with `registrySchedules` (two
    Deployments with disjoint selectors, each live and running only its registry). The e2e image is the static binary on the release image's pinned
    distroless base, because the dev container's Docker client has no BuildKit.

## Consequences

- `make test-e2e` runs locally, like the other kind suites; CI runs `test-chart` and
  `test-wizard`.
- Chart values for the init wizard (spec 5.12, optional) remain to be generated from answers.
