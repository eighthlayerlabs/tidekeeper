<p align="center">
  <img src="docs/assets/logo.svg" alt="tidekeeper logo" width="128">
</p>

<h1 align="center">tidekeeper</h1>

<p align="center">Container registry retention that never deletes what is in use.</p>

<p align="center">
  <a href="https://github.com/eighthlayerlabs/tidekeeper/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/eighthlayerlabs/tidekeeper/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/eighthlayerlabs/tidekeeper/actions/workflows/scheduled.yml"><img alt="nightly" src="https://github.com/eighthlayerlabs/tidekeeper/actions/workflows/scheduled.yml/badge.svg"></a>
  <a href="https://codecov.io/gh/eighthlayerlabs/tidekeeper"><img alt="Coverage" src="https://codecov.io/gh/eighthlayerlabs/tidekeeper/graph/badge.svg"></a>
  <a href="https://goreportcard.com/report/github.com/eighthlayerlabs/tidekeeper"><img alt="Go Report Card" src="https://goreportcard.com/badge/github.com/eighthlayerlabs/tidekeeper"></a>
  <a href="https://scorecard.dev/viewer/?uri=github.com/eighthlayerlabs/tidekeeper"><img alt="OpenSSF Scorecard" src="https://api.scorecard.dev/projects/github.com/eighthlayerlabs/tidekeeper/badge"></a>
  <a href="https://github.com/eighthlayerlabs/tidekeeper/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/eighthlayerlabs/tidekeeper"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/eighthlayerlabs/tidekeeper"></a>
  <a href="https://artifacthub.io/packages/search?repo=tidekeeper"><img alt="Artifact Hub" src="https://img.shields.io/endpoint?url=https://artifacthub.io/badge/repository/tidekeeper"></a>
  <a href="https://github.com/eighthlayerlabs/tidekeeper/releases"><img alt="Downloads" src="https://img.shields.io/github/downloads/eighthlayerlabs/tidekeeper/total"></a>
</p>

> **Status: pre-1.0.** Most cloud adapters are experimental (see [Providers](#providers) and
> [`docs/status.md`](docs/status.md)). Only `apply` deletes, and only with both keys
> ([`docs/guides/apply.md`](docs/guides/apply.md)).

## What it does

tidekeeper applies declarative retention policies to container registries (Azure ACR, AWS ECR,
Google Artifact Registry including `gcr.io`, GitHub Container Registry, Docker Hub,
DigitalOcean, Harbor and OVHcloud, and any OCI registry) and decides which images to keep and
which to delete.

- **Usage-aware:** images referenced by Kubernetes workloads (pods, deployments including those
  scaled to zero, rollback ReplicaSets, statefulsets, daemonsets, jobs, cronjobs and opt-in CRDs)
  and by declared external sources are protected by digest.
- **Safe by default:** `plan` is the default; deleting requires two independent keys, one in the
  policy and one in the deployment. Any doubt fails closed.
- **Explainable:** every decision in the JSON report says which rule or protection won and why.
- **Small and auditable:** one static binary per provider, minimal dependencies, distroless
  nonroot images.

![Rules vote, protections veto, safeguards limit: an old image in use stays](docs/assets/illustrations/decide.gif)

More in [how tidekeeper works](docs/guides/concepts.md).

## What it does not do

- It does not watch events; it is a batch job (CronJob, Job, local CLI or internal scheduler).
- It does not clean node image caches.
- **It does not protect usage it cannot see.** Images used outside the declared clusters and
  external usage sources (VMs, serverless services, laptops, CI) are not protected. Use
  `protectedReferences`, external snapshots, `minAge` and `minKeep`.

## Install

- **Binaries:** release archives for Linux and macOS (amd64, arm64) on
  [GitHub Releases](https://github.com/eighthlayerlabs/tidekeeper/releases), with a signed
  `SHA256SUMS`. Verify them as described in [`docs/operations.md`](docs/operations.md#verifying-a-release).
- **Go:** every binary installs with `go install`, for example

  ```sh
  go install github.com/eighthlayerlabs/tidekeeper/cmd/tidekeeper-oci@latest
  go install github.com/eighthlayerlabs/tidekeeper/providers/acr/cmd/tidekeeper-acr@latest
  go install github.com/eighthlayerlabs/tidekeeper/allinone/cmd/tidekeeper@latest
  ```

- **Container images:** one per binary of the [Providers](#providers) table, for example
  `ghcr.io/eighthlayerlabs/tidekeeper-oci`, signed like the archives.
- **Helm chart:** one chart for every provider ([chart README](charts/tidekeeper/README.md)):

  ```sh
  helm install tidekeeper oci://ghcr.io/eighthlayerlabs/charts/tidekeeper \
    -n tidekeeper --create-namespace -f my-values.yaml
  ```

## Quick start (plan mode)

![An image 120 days old survives a 30-day rule because production still runs it](docs/assets/demos/quickstart.gif)

Install a binary (see [Install](#install)), build from source, or use the development container:

```sh
tidekeeper-init                                    # assistant: writes tidekeeper.yaml and its setup steps
tidekeeper-oci validate --config tidekeeper.yaml   # offline validation
tidekeeper-oci preflight --config tidekeeper.yaml  # connectivity and permissions, no changes
tidekeeper-oci plan --config tidekeeper.yaml       # JSON report of what would be deleted
```

Try it now against a throwaway local registry (Docker and `make` only; nothing is deleted):

```sh
make dev-image registry-up run-local   # seeds demo images into registry:3, prints the plan
make registry-down
```

## Providers

| Provider | Binary | Preferred authentication | Status |
|---|---|---|---|
| Azure Container Registry | `tidekeeper-acr` | Microsoft Entra Workload ID | experimental¹ |
| Amazon ECR | `tidekeeper-ecr` | IRSA / EKS Pod Identity | experimental¹ |
| Google Artifact Registry (incl. `gcr.io`) | `tidekeeper-gar` | Workload Identity Federation | experimental¹ |
| GitHub Container Registry | `tidekeeper-ghcr` | Personal access token (classic) | experimental¹ |
| Docker Hub | `tidekeeper-dockerhub` | Organization access token | experimental¹ |
| DigitalOcean Container Registry | `tidekeeper-do` | Personal access token with custom scopes | experimental¹ |
| Harbor | `tidekeeper-harbor` | Project robot account | tested against Harbor v2.16.0 |
| OVHcloud Managed Private Registry (Harbor-based) | `tidekeeper-harbor` | Project robot account | experimental¹ |
| Any OCI Distribution registry | `tidekeeper-oci` | Basic, bearer token or mTLS | tested against `registry:3` |
| All of the above | `tidekeeper` | — | per provider |

¹ **Experimental: not validated against the real service.** Contract tests use fakes built
from the provider's published API documentation; no live registry has been contacted yet.
Unclear provider behaviours are handled conservatively (locked or ambiguous artifacts are not
touched), but listing or authentication may still fail against the real service. Run `plan`
first and report problems. Each cloud adapter loses this label once validated in a sandbox
account (`docs/status.md`).

Every authentication method: [`docs/auth/`](docs/auth/README.md). Provider details and sources:
[`docs/providers/`](docs/providers/README.md).

## Documentation

- [Operating tidekeeper](docs/operations.md): roll-out, day to day, recovery, verifying a release
- Reference: [configuration](docs/reference/config.md), [command line](docs/reference/cli.md),
  [chart values](charts/tidekeeper/README.md#values)
- [Design](docs/design.md) and [architecture decisions](docs/adr/README.md)
- Guides: [how it works](docs/guides/concepts.md), [getting started](docs/guides/getting-started.md),
  [the configuration assistant](docs/guides/init.md), [applying a plan](docs/guides/apply.md),
  [scheduling](docs/guides/scheduling.md), [cluster access and topology](docs/guides/cluster-access.md),
  [plans in pull requests](docs/guides/ci.md)
- [Helm chart](charts/tidekeeper/README.md): CronJob, Job or Deployment, per-provider identity,
  values schema derived from the configuration schema
- [Agent skills](skills/README.md) that guide setup from Claude Code, OpenCode and similar agents
- How the documentation [GIFs](docs/demos/README.md) and [diagrams](docs/illustrations/README.md)
  are made
- [Dependencies](docs/dependencies.md) and the generated [dependency report](docs/deps-report.md)
- [Contributing](CONTRIBUTING.md), [security policy](SECURITY.md),
  [code of conduct](CODE_OF_CONDUCT.md)

## Disclaimer

tidekeeper deletes data from container registries. It is provided "AS IS", without warranties or
conditions of any kind (see sections 7 and 8 of the Apache License 2.0). Neither the project nor
its contributors are liable for any loss or damage arising from its use, including damage caused
by misconfiguration, defects in tidekeeper, or failures or behaviour changes in provider APIs,
third-party libraries or SDKs. Always run `plan` before `apply` and test policies on
non-production registries. Before deleting anything, put a well-planned recovery mechanism in
place: backups or replicas of the images you cannot afford to lose, and/or a soft-delete feature
with a retention window long enough to notice mistakes, and the ability to rebuild and push any
image on demand.

## Support the project

Sponsorship options (GitHub Sponsors and Buy Me a Coffee) will be listed here once the accounts
are open.

## License

[Apache-2.0](LICENSE). Contributions are accepted under the
[Developer Certificate of Origin](https://developercertificate.org/).
