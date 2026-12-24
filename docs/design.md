# tidekeeper — Design

Status: F0 draft, 2026-12-17. Decisions are recorded in [`adr/`](adr/README.md); the grilling
record is in [`grilling-log.md`](grilling-log.md). Provider facts, with sources, live in
[`providers/`](providers/).

## 1. Purpose

tidekeeper applies declarative retention policies to container registries and deletes what the
policy allows, while **never deleting an image that is in use** unless the configuration
explicitly says so for that scope. It is a batch tool: it runs, acts and exits.

### Goals

- Safe by default: `plan` is the default; deleting needs two independent keys (ADR 0010).
- Usage-aware: images referenced by Kubernetes workloads (and declared external sources) are
  protected by registry + repository + digest (ADR 0003, 0014, 0024).
- Fail-closed: any doubt (unreachable cluster, stale snapshot, API error, unresolvable tag,
  failed validation) means no deletion in the affected scope.
- Deterministic and idempotent: same state + config + `referenceTime` → same plan; retried
  deletions of absent objects are no-ops (ADR 0017, 0027).
- Small static binaries with minimal dependencies (ADR 0004, 0028).
- Explainable: every decision carries its reason and losing votes (ADR 0008, 0022).

### Non-goals

- Not a controller or admission webhook; it does not watch events.
- Does not clean node image caches (node caches are not usage).
- Does not protect usage it cannot see: anything outside declared sources is unprotected.
- Does not render manifests from Git to learn historical images (Argo CD revision history).

## 2. Architecture

```text
            +----------------------+      +-------------------------+
 config --> | validate (phases 1-5)| ---> | preflight (phase 6)      |
            +----------------------+      +-------------------------+
                                                     |
      +----------------------------+     +-----------v-------------+
      | usage sources              | --> | usage snapshot(s)        |
      |  kubernetes (in-cluster,   |     |  (versioned JSON)        |
      |  remote allowlist), helm*, |     +-----------+-------------+
      |  snapshots file/https/oci, |                 |
      |  protectedReferences       |                 v
      +----------------------------+     +-------------------------+
                                         | decision engine          |
      +----------------------------+     |  scope -> rule votes ->  |
      | provider adapter           | --> |  merge -> protections -> |
      |  inventory (repos, tags,   |     |  safeguards -> plan      |
      |  digests, dates, sizes)    |     +-----------+-------------+
      +----------------------------+                 |
                                                     v
                                         +-------------------------+
                                         | authz (two keys) +       |
                                         | apply (phase 7, lock,    |
                                         | revalidate, delete/untag)|
                                         +-----------+-------------+
                                                     v
                                         report (JSON | table | md)
```

`*` opt-in, separate ServiceAccount (ADR 0007).

### 2.1 Components (packages)

| Package | Responsibility |
|---|---|
| `internal/core` | Domain types: Registry, Repository, Manifest (digest, tags, mediaType, artifactType, dates, size, children, subject), UsageRef, Decision, Reason |
| `internal/config` | Load YAML/JSON, duplicate-key detection, embedded schema, defaults, hierarchical overrides with provenance, env overrides for non-secrets |
| `internal/validate` | Phases 1-7 with structured results (`ok/warn/fail`, field path) and exit codes (ADR 0016) |
| `internal/policy` | Rules, legacy aliases, safeguards, static incompatibility analysis |
| `internal/decision` | Vote merge, hard protections, usage matching, fail-closed states, dynamic analysis |
| `internal/usage` | Minimal Kubernetes client, collectors, snapshot format, external sources, `collect` |
| `internal/clusters` | Cluster allowlist, per-type authentication, `clustersFrom` |
| `internal/auth` | `authRef` resolution (env, file, mounted secret), authType policy per provider, redaction hooks |
| `internal/authz` | Two-key check, plan hash, reviewed-plan verification |
| `internal/apply` | Lock/Lease, revalidation, idempotent delete/untag, volume safeguards, partial reports |
| `internal/providers/<p>` | Adapters implementing the provider interface |
| `internal/schedule` | Cron parser and internal scheduler for `run --schedule` |
| `internal/logging` | slog setup (JSON default), Datadog attribute mapping, redaction |
| `internal/output` | Report model, deterministic JSON, table and Markdown renderers |
| `internal/wizard` | Extensible question/step registry (separate `tidekeeper-init` binary) |
| `internal/x` | Small owned utilities instead of trivial dependencies |

Layout and modules: ADR 0029.

### 2.2 Provider interface (sketch)

```go
// Provider is implemented by every registry adapter.
type Provider interface {
    Name() string                                   // "acr", "ecr", ...
    Capabilities() Capabilities                     // untag, lastPulled, deleteByDigest, softDelete, ...
    ValidateEndpoint(endpoint string) error         // phase 3, provider naming rules
    ValidateRepository(name string) error
    Preflight(ctx context.Context) PreflightResult  // DNS/TCP/TLS/auth/list/delete-permission (D13)
    ListRepositories(ctx context.Context) ([]string, error)
    ListManifests(ctx context.Context, repo string) ([]core.Manifest, error)
    GetManifest(ctx context.Context, repo, digest string) (core.ManifestDetail, error) // revalidation, recovery record
    DeleteManifest(ctx context.Context, repo, digest string) (core.ActionResult, error)
    Untag(ctx context.Context, repo, tag string) (core.ActionResult, error)           // ErrUnsupported if !Capabilities.Untag
}
```

`Capabilities` drives validation: a rule that needs `lastPulled` on a provider that lacks it is a
phase 3 error.

Implemented in F4 (`internal/providers`, ADR 0033): `ListRepositories`, `ListManifests`, `Delete`
and `Untag` with `deleted | untagged | noop` outcomes; validation hooks and capabilities live in
`internal/providers/spec`. Preflight probes (`providers.Prober`: endpoint, ping, repository
existence, delete permission) arrived in F6 (ADR 0036); apply revalidates tags through
`providers.TagResolver` (F8).

## 3. Configuration model

YAML or JSON, same model, validated against `schema/config.v1.schema.json` (embedded).

Precedence (low → high): binary defaults → `defaults` block → registry → repository override (exact
name or pattern; most specific wins: exact > longest literal prefix > pattern with fewer wildcards;
true ties are a phase 3 error) → `TIDEKEEPER_*` env for non-secret values. `explain` shows the
effective value and its origin for every key.

```yaml
version: 1
provider: acr
defaults:
  dryRun: true
  protectInUse: true
  safeguards: { minKeep: 3, minAge: 7d, maxDeletePercent: 50, maxDeletePerRun: 500 }
clustersFrom: ./clusters.yaml        # or inline `clusters:`; never both
externalUsageSources:
  - name: vm-inventory
    snapshot: { https: { url: https://inventory.example.com/usage.json }, maxAge: 24h }
registries:
  - name: main
    endpoint: myregistry.azurecr.io
    authRef: { authType: workload-identity }
    usageSources:
      - kubernetes: { clusters: [prod-eu, staging-eu] }
      - external: vm-inventory
    protectedReferences: [ "base/runtime:stable" ]
    rules:
      - delete: { olderThanDays: 30 }
      - keep:   { tagRegex: '^v\d+\.\d+\.\d+$', semverKeep: { perMajor: 5 } }
      - keep:   { tagPrefix: 'release-', keepLast: 3 }
    repositories:
      - match: "apps/legacy-*"
        rules:
          - delete: { untagged: true }
```

Hostnames, names and paths above are fictitious.

## 4. Execution model

| Subcommand | Phases | Network | Deletes |
|---|---|---|---|
| `validate` | 1-5 | no | no |
| `explain` | 1-5 + effective config (and `--schedules`) | no | no |
| `preflight` | 1-6 | yes | no |
| `inventory` | 1-5 + listing (phase 6 from F6); writes the `--inventory-file` format | yes | no |
| `plan` | 1-6 + decision | yes | no |
| `apply` | 1-7 + deletion (two keys) | yes | yes |
| `run` | `plan`/`apply` repeatedly on `--schedule` | yes | per keys |
| `collect` | read one cluster, publish snapshot | yes | no |
| `init` | wizard (`tidekeeper-init` and all-in-one only) | no | no |

Phases (spec 5.9): 1 input, 2 schema, 3 semantics, 4 credentials (offline), 5 run coherence, 6
preflight, 7 apply safety. Errors are collected within a phase; a failed phase stops the run with
its exit code. `--registry <name>` restricts the run; multi-registry runs isolate failures and cap
concurrency (`maxConcurrentRegistries`, default 2). Usage is collected once per run per cluster
set and shared by all registries.

## 5. Decision engine

ADR 0008. For each repository: scope → independent votes → conservative merge → hard
protections → safeguards → decision. Decisions: `keep`, `delete`, `untag`, `blocked-in-use`,
`unknown-usage`, `protected`, `skipped-safeguard`, `skipped-changed`, `skipped-locked`,
`skipped-unsupported`. Indexes protect their children; kept subjects protect their referrers,
and with `orphanReferrers` the referrers of a deleted subject follow it, after it (ADR 0048);
untag never cascades into deletion within the same run (ADR 0009).

Usage matching: registry + repository + digest. Resolution: container status `imageID` → digest in
`spec.image` → tag resolution at collection time → otherwise the repository is `unknown-usage`
(ADR 0024). tidekeeper's own image counts as in use.

## 6. Apply

ADR 0010, 0015, 0027. Volume safeguards are checked before the first deletion; the registry lock is
acquired; each digest is re-read before deletion (tags, digest, usage) and skipped if changed;
deletions are idempotent (404 / `MANIFEST_UNKNOWN` → `noop`); the first 403 stops that registry
(ADR 0013); a recovery record (original manifest JSON + tags) is written before each deletion.

## 7. Output and logging

ADR 0022. JSON by default for logs (stderr, one object per line, Datadog attributes; see
`research/logging-datadog.md`) and reports (stdout or file). Table and Markdown on request.

## 8. Deployment

Binaries and images per provider plus all-in-one (ADR 0004). One Helm chart for all providers
(ADR 0006, 0026): CronJob per provider instance or per registry, Job, debug Pod, Deployment with
internal scheduler; ServiceAccount with provider identity annotations; read-only collector
ClusterRole; namespaced Lease Role; optional NetworkPolicy; existing Secrets / ExternalSecret;
restrictive securityContext (nonroot, read-only root FS, no capabilities, seccomp RuntimeDefault).
Remote cluster access: `research/cluster-access.md` (to become `guides/cluster-access.md`).

## 9. Security model

- Two keys for deletion; reviewed plans optional.
- Collector RBAC: get/list on workload kinds and namespaces only; no secrets (except opt-in Helm
  collector with its own ServiceAccount and namespaced Roles).
- Secrets only by reference (env, file, mounted Secret, external manager); never logged; central
  redaction of every value read, of Authorization values and JWTs, in logs, command output and
  report files (a plan is redacted before it is hashed); discouraged authTypes blocked without
  an explicit, recorded exception.
- `make test-security` (CI) checks these invariants black-box in `test/security`: no secret in
  any output even when a registry echoes it, deletes only by digest, credentials never follow a
  redirect to another host, token realms on internal addresses refused, unknown usage deletes
  nothing.
- Cluster allowlist: only declared clusters are contacted.
- Images: distroless/static or scratch, nonroot, no shell; signed with cosign; SBOM attached.
- Disclaimer and recovery guidance (ADR 0031).

## 10. Testing strategy

Spec section 7. Unit (rules, safeguards, config, validation, decision properties), fuzzing
(configuration, manifests, references, cron, semver, and everything read from outside: provider
responses, pagination links, `Retry-After`, referrers, usage snapshots, kubeconfigs, plan
files; every `Fuzz*` target runs in CI for 10 s and nightly for longer), golden files (plans,
logs), contract tests per provider with sanitized HTTP fixtures, integration against
`distribution/distribution` in a container, usage tests and E2E in kind, chart tests (lint,
unittest, kubeconform, schema, Go/Helm validator parity), security tests (`test/security`),
dependency isolation checks per binary.
Coverage thresholds: ADR 0019.

## 11. Phases

Spec section 8 (F0-F12), with these adjustments from the grilling:

- F7 also covers `collect`, snapshot sources, `extraWorkloadKinds`, `helmReleases` (opt-in) and
  last-valid-snapshot reuse.
- F8 covers two keys and `apply --plan-file`; the automatic approval gate is v1.x.
- F9 providers: ECR, GAR (incl. gcr.io), Docker Hub, DigitalOcean, Harbor/OVH, GHCR.
- F10 also settles D22 (agent skills) and writes `skills/`.
- F12 includes the disclaimer surfaces and the owner action checklist.

## 12. Open items

- D22: agent skills shape (F10).
- Docker Hub tag deletion route and digest-delete semantics are contradictory in official docs;
  must be confirmed (read-only/contract evidence) before the Docker Hub adapter (F9).
- Logging: never emit top-level `host`/`hostname` keys (Datadog overrides the Agent hostname);
  use `registry.host` (`research/logging-datadog.md`).
- Startup self-check: the hub warns if SelfSubjectAccessReview shows it can read Secrets.
- Provider capability matrix and planner consequences: `providers/README.md`.
- Facts marked UNVERIFIED in `providers/*.md` and `research/*.md` must be confirmed before the
  corresponding implementation phase.
- Owner action items: see `grilling-log.md`.
