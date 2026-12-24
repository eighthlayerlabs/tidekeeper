# Plans in pull requests

![The CI job validates the configuration, then writes the plan in Markdown for the pull request](../assets/demos/ci.gif)

Review what a configuration change would delete before it merges: a CI job validates the
configuration and posts its plan, in Markdown, as a comment on the pull request. The job only
plans; deleting stays with the scheduled run that has both apply keys ([applying a
plan](apply.md)).

- Workflow for GitHub Actions: [`examples/ci/github-actions-plan.yml`](../../examples/ci/github-actions-plan.yml).
  Copy it to `.github/workflows/`, then set `CONFIG`, `BINARY` (the binary of your provider)
  and `TIDEKEEPER_VERSION`.
- It installs the release archive after verifying `SHA256SUMS` and its signature
  ([verifying a release](../operations.md#verifying-a-release)), runs `validate`, then
  `plan --output-format markdown`, and updates one comment per pull request.

## Usage without cluster access

A CI runner usually cannot reach the clusters. Let each cluster publish its usage and plan from
those snapshots ([cluster access](cluster-access.md), push topology):

```sh
# in every cluster, every few minutes (CronJob)
tidekeeper-oci collect --config collect.yaml --cluster prod-eu \
  --publish registry.example.com/tidekeeper/usage:prod-eu
```

```yaml
usageSources:
  - snapshot: {oci: "registry.example.com/tidekeeper/usage:prod-eu", maxAge: 2h}
```

A missing or stale snapshot makes the registry's usage unknown, and the plan deletes nothing
there. A complete configuration:
[`examples/use-cases/ci-plan-from-snapshots.yaml`](../../examples/use-cases/ci-plan-from-snapshots.yaml).

## Security

The plan sends the credentials the configuration references to the endpoints the
configuration declares, and a pull request can change both:

- Run the job only for pull requests from the repository itself. GitHub gives no secrets to
  pull requests from forks; the example skips them. Never use `pull_request_target`, which
  would run a fork's configuration with your secrets.
- Give the job read-only registry credentials: listing needs no delete permission.
- Outputs are redacted, but a registry the configuration points to receives the credentials
  themselves.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Planned |
| 10–50 | The configuration is invalid (`validate` fails first) |
| 60 | No registry could be planned |
| 80 | Some registries could not be planned |

The comment is posted in every case; the job fails afterwards when the code is not 0.
