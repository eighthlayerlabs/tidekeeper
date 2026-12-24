# The configuration assistant (`tidekeeper-init`)

`tidekeeper-init` (or `tidekeeper init` in the all-in-one binary) asks what tidekeeper needs and
writes two files:

- `tidekeeper.yaml`: the configuration, written only after it passes validation phases 1-4.
- `tidekeeper.setup.md`: the setup steps for each registry's authentication, taken from the same
  files as [`docs/auth/`](../auth/README.md), plus the secrets the configuration references and
  how to verify it.

It runs on a workstation. Runtime binaries do not link it.

![A few answers become a validated configuration and its setup steps](../assets/demos/init.gif)

```sh
tidekeeper-init                                  # interactive
tidekeeper-init -answers answers.yaml            # no questions: for automation and agents
tidekeeper-init -output prod.yaml -steps prod.setup.md -force
```

It never asks for, or writes, a secret value. Secrets are referenced: an environment variable
(`env:NAME`) or a file (`file:/path`) that you provide before running tidekeeper.

## What it asks

1. **Provider**, then one or more **registries**: name, endpoint, and repositories. Repositories
   are required for GHCR, Docker Hub and GAR, which have no catalog.
2. **Authentication**: the provider's authTypes, preferred first. A discouraged type needs a
   reason, which is recorded in the file. Then the parameters, user name and secret references
   that the type needs: exactly what `validate` will check.
3. **What may be deleted**: images older than N days; images not pulled for N days, on providers
   that record pulls; untagged images.
4. **What must be kept regardless**: the N newest images, exact tags, tag prefixes, and the N
   newest semantic versions of each major. Keep wins over delete.
5. **Usage**: the cluster tidekeeper runs in. Without one, you must give a reason to accept
   consumers that tidekeeper cannot see.
6. **Safeguards**: the minimum age, the minimum number of images to keep, and the largest
   percentage of a repository one run may delete.

## Answer files

The same questions as YAML. Unknown fields are rejected. One example per provider lives in
[`test/fixtures/wizard/`](../../test/fixtures/wizard); `make test-wizard` checks that each one
produces a valid configuration.

```yaml
provider: ghcr                      # acr, ecr, gar, ghcr, dockerhub, digitalocean, harbor, oci
registries:
  - name: main
    endpoint: ghcr.io
    repositories: [example-org/web, example-org/tools/cli]
    auth:
      type: static-token
      params: {}                    # e.g. {organization: example} for a Docker Hub organization token
      secrets: {token: env:GHCR_TOKEN}   # env:NAME or file:/path, never the value
      discouragedReason: ""         # required for discouraged authTypes
    delete: {olderThanDays: 30, untagged: true, notPulledSinceDays: 0}
    keep: {newest: 10, tags: [latest], prefixes: [release-], semverPerMajor: 0}
    transport: {caFile: ""}         # self-hosted registries (harbor, oci) only
clusters:
  - {name: prod-eu, inCluster: true}
unmonitoredReason: ""               # instead of clusters: why unmonitored consumers are acceptable
safeguards: {minAge: 7d, minKeep: 3, maxDeletePercent: 50}
schedule: ""                        # only for `run --schedule`; empty for a Kubernetes CronJob
```

Each keep item becomes a keep rule and each delete item a delete rule (`old`, `unpulled`,
`untagged`, `newest`, `tags`, `prefix-N`, `semver`). For anything else, such as streams, size
quotas or duplicates, edit the generated file; the rule catalogue is in
[how it works](concepts.md) and [`examples/use-cases/`](../../examples/use-cases).

## Extending it

Each provider, and each authType that needs more than validation asks, registers an extension
in `internal/wizard` (`wizard.Register`) with its own questions and notes. The core does not
change. A new authType also needs its guide at `docs/auth/<provider>/<authType>.md`;
a test fails while one is missing.
