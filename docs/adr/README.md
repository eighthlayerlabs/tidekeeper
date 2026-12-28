# Architecture Decision Records

| ADR | Title | Status |
|---|---|---|
| [0001](0001-language-go.md) | Implementation language: Go | accepted |
| [0002](0002-name-and-location.md) | Name, repository and naming conventions | accepted |
| [0003](0003-topology-and-usage-sources.md) | Deployment topology and usage sources | accepted |
| [0004](0004-binaries-and-modules.md) | Binaries per provider, all-in-one, module per adapter | accepted |
| [0005](0005-minimal-kubernetes-client.md) | Own minimal Kubernetes client | accepted |
| [0006](0006-chart-workloads-and-schedules.md) | Chart workloads, schedules, usage sharing | accepted |
| [0007](0007-helm-release-history.md) | Helm release history as opt-in source | accepted |
| [0008](0008-rule-model.md) | Rule model: independent votes, conservative merge | accepted |
| [0009](0009-untag-and-untagged.md) | Untag versus delete, untagged manifests | accepted |
| [0010](0010-apply-authorization.md) | Two keys and reviewed plans | accepted |
| [0011](0011-license-and-dco.md) | Apache-2.0 and DCO | accepted |
| [0012](0012-provider-scope.md) | Provider scope | accepted |
| [0013](0013-delete-permission-verification.md) | Delete permission verification | accepted |
| [0014](0014-external-usage.md) | Usage outside Kubernetes | accepted |
| [0015](0015-locking.md) | Lease and file lock per registry | accepted |
| [0016](0016-exit-codes.md) | Exit codes | accepted |
| [0017](0017-clock-and-reference-time.md) | Injectable clock and referenceTime | accepted |
| [0018](0018-size-semantics.md) | Size semantics and units | accepted |
| [0019](0019-coverage.md) | Coverage thresholds | accepted |
| [0020](0020-libraries.md) | Library choices | accepted |
| [0021](0021-versioning.md) | Versioning across components | accepted |
| [0022](0022-report-and-output.md) | Report and output formats | accepted |
| [0023](0023-safeguard-defaults.md) | Safeguard defaults, no-barrier acknowledgement | accepted |
| [0024](0024-unresolvable-tags.md) | Unresolvable tag references | accepted |
| [0025](0025-shared-cluster-definitions.md) | Shared cluster definitions | accepted |
| [0026](0026-chart-validation.md) | Validation inside the Helm chart | accepted |
| [0027](0027-signals-and-resumption.md) | Signals and resumption | accepted |
| [0028](0028-dependency-policy.md) | Dependency policy | accepted |
| [0029](0029-repository-layout.md) | Repository layout with nested modules | accepted |
| [0030](0030-secret-file-permissions.md) | Secret file permissions | accepted |
| [0031](0031-disclaimer.md) | Liability disclaimer | accepted |
| [0032](0032-agent-skills.md) | Agent skills | accepted (ADR 0044) |
| [0033](0033-oci-adapter-and-discovery.md) | Generic OCI adapter: discovery, transport, listing | accepted |
| [0034](0034-unknown-dates-fail-closed.md) | Unknown dates never make a manifest deletable | accepted |
| [0035](0035-provider-modules-in-practice.md) | Provider modules in practice: replaces, all-in-one, contract tests | accepted |
| [0036](0036-registry-preflight.md) | Preflight (phase 6): registries, clusters, usage sources | accepted |
| [0037](0037-kubernetes-usage-collector.md) | Kubernetes usage collector | accepted |
| [0038](0038-push-topology-and-registry-ownership.md) | Push topology, snapshot freshness, one owner per registry | accepted |
| [0039](0039-custom-kinds-helm-history-last-snapshot.md) | Custom workload kinds, Helm release history, last snapshot reuse | accepted |
| [0040](0040-apply-execution.md) | Apply execution: fresh plan, intersection, sequential deletion | accepted |
| [0041](0041-internal-scheduler.md) | Internal scheduler: `run --schedule` | accepted |
| [0042](0042-harbor-adapter.md) | Harbor adapter | accepted |
| [0043](0043-cloud-adapters.md) | GHCR, Docker Hub, DigitalOcean, GAR and ECR adapters | accepted |
| [0044](0044-init-wizard-and-skills.md) | The init wizard and the agent skills (D22) | accepted |
| [0045](0045-helm-chart.md) | The Helm chart, `explain --schedules` and liveness | accepted |
| [0046](0046-release-and-reference-docs.md) | Release pipeline and generated reference documents | accepted |
| [0047](0047-orphan-referrers.md) | `orphanReferrers` | accepted |
| [0048](0048-referrers-follow-their-subject.md) | Referrers follow their subject | accepted |
| [0049](0049-go-install-for-every-binary.md) | `go install` for every binary | accepted |
| [0050](0050-cluster-workload-identity.md) | Workload identity towards remote clusters | accepted |
| [0051](0051-prometheus-metrics.md) | Prometheus metrics | accepted |

ADRs decided by the owner during the grilling are binding; ADRs delegated to the implementer
can be reverted by the owner with a superseding ADR.
