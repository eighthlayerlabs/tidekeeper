# Grilling log (F0)

Working record of design decisions taken during the F0 grilling. Each entry will be
formalised as an ADR in `docs/adr/`. Last update: 2026-12-17.

Status: grilling closed on 2026-12-17 (only D22, agent skills shape, deferred to F10).

## Decided

### D0 — Language

Go. Minimum version: latest stable at F1 time, pinned in `build/Dockerfile.dev`.

### D1 — Name, location, docs language

- Project: **tidekeeper**.
- Repository: `github.com/eighthlayerlabs/tidekeeper` (new organization, free on GitHub and Docker Hub as of 2026-12-17).
- Go module: `github.com/eighthlayerlabs/tidekeeper`.
- Binaries: `tidekeeper-<provider>`; images: `ghcr.io/eighthlayerlabs/tidekeeper-<provider>`.
- Second apply key: `TIDEKEEPER_APPLY` / `--apply`.
- Chart: `tidekeeper`.
- Documentation language: English.
- Known name clash (unrelated domain): `OpenNerdz/tidekeeper`, a TIDAL music downloader.

### D2 — Topology

- v1: multiple combinable topologies through per-registry `usageSources`:
  `kubernetes` (in-cluster and remote, allowlisted), `snapshot` (file, https, oci) and a
  `collect` subcommand that publishes a snapshot. Hub/pull (B) is the recommended
  topology and the first one covered by E2E; per-cluster (C) and push (A) are alternatives.
- v1: per-cluster "last valid snapshot" reuse bounded by `maxAge`, opt-in, always warned.
- v1: only image manifests are evaluated by default; charts, signatures, SBOMs and other
  artifacts are protected unless opted in by artifactType/mediaType.
- v1.x: ArgoCD `Application` usage source (interface prepared in v1).
- Carried to D5: schedules controlled from a single place, automatic deterministic
  spreading of times and overlap detection.

### D3 — Binaries

- One binary per provider (`tidekeeper-acr`, `-ecr`, `-gar`, `-dockerhub`, `-do`, `-ovh`,
  `-oci`), each managing N registries over the shared core.
- Plus one all-in-one binary with every adapter (`tidekeeper`), confirmed 2026-12-17:
  published as release asset and image; per-provider images remain the chart default and
  the recommended runtime choice; the all-in-one is documented for local/CI convenience
  and accepts any compiled-in `provider` in the config.
- Provider SDKs only for identity/credentials; list/delete through the OCI Distribution
  API or provider REST over net/http unless the provider docs prove the SDK is needed
  (likely ECR `BatchDeleteImage`, to verify).
- One Go module per provider adapter, composed with `go.work` (ADR).

### D4 — Usage collector

- Own minimal Kubernetes client over net/http in `internal/usage`, linked into every
  binary (including `collect`); no client-go (ADR).
- Fixed base kinds per cluster: pods, replicasets, deployments, statefulsets, daemonsets,
  jobs, cronjobs, namespaces. Cost = clusters (1..N, user topology) x kinds x pages.
- Cluster auth: in-cluster SA token, bearer token file, client cert + CA (generic, stdlib
  TLS); native cloud auth (AKS Entra / EKS SigV4 / GKE oauth2) only through the identity
  library already linked in the binary; kubeconfig `exec` plugins only for local runs.
  Cross-cloud clusters: generic token, `collect` snapshot or the all-in-one binary.
- Signing and identity always via official libraries (P16).
- Contract tests with real API responses recorded from kind across several versions.
- Fail-closed on unknown API versions or missing fields.
- v1 includes opt-in `extraWorkloadKinds` per cluster (group/version/resource + image
  paths), read-only, checked with SelfSubjectAccessReview in preflight, fail-closed if the
  CRD or permission is missing; chart extends the ClusterRole. Documented and kind-tested
  examples: KEDA `ScaledJob`, Argo `CronWorkflow`.

### D5 + P2 — Chart workloads and usage sharing

- Hybrid: by default one CronJob per provider instance (all its registries, usage read
  once, bounded concurrency, per-registry failure isolation). A registry with its own
  `schedule` in values gets a dedicated CronJob with `--registry <name>`.
- Schedules live in one release's values; unset schedules get a deterministic offset
  derived from the name inside a configurable window (Jenkins `H`-like).
- `helm template` fails if two CronJobs manage the same registry; `explain --schedules`
  lists runs and warns on overlaps over the same clusters.
- Optional `collect` CronJob publishes a shared usage snapshot (OCI/https) consumed with
  `maxAge`; otherwise per-registry CronJobs recompute usage (accepted).
- Job via `oneshot.enabled`; Pod for debugging only; Deployment only with
  `run --schedule`, 1 replica and Lease.
- CronJob: `concurrencyPolicy: Forbid`, `startingDeadlineSeconds`, `backoffLimit`,
  `activeDeadlineSeconds`, history limits.
- P4 (ADR proposal): schedule in chart for CronJob; in config only for `run --schedule`.

### D6 + P7 — Helm release history

- Default: Helm release history is NOT a usage source; rollback targets outside the live
  cluster state are not protected. Every plan/apply emits a warning and records it in the
  output, pointing to `minAge`, `minKeep` and `protectLastNDigestsPerRepository`.
- v1 includes an opt-in `helmReleases` usage source, enabled per cluster and namespace
  list, that protects images referenced by stored Helm revisions (all revisions or the
  last N, user-chosen).
  - Storage drivers: Secret (default Helm driver) and ConfigMap.
  - Secret access requires an explicit acknowledgement with a mandatory reason, is warned
    on every run and recorded in the output.
  - Privilege separation by default: the chart runs a dedicated `collect --source helm`
    workload with its own ServiceAccount and namespaced Roles (only the selected
    namespaces, `get/list secrets`), publishing an images-only snapshot; the cleaner never
    reads Secrets. Decoded release content is never logged or persisted beyond image refs.
  - Fail-closed: if enabled and unreadable, affected registries are blocked.
- New safeguard `protectLastNDigestsPerRepository` (optional).
- Final adjustment: no automatic adaptation or tooling detection. Reading secrets is
  purely the user's decision (off by default). The warning is a single static message.
- Documentation (operations guide + `helmReleases` reference) explains why and when the
  source is worth enabling, to guide the user:
  - useful with Helm CLI releases and Flux `HelmRelease` (both use Helm storage);
  - useless with Argo CD (renders with `helm template`, no releases; per-revision images
    would require rendering from Git, out of scope), Flux Kustomization, kubectl or
    Kustomize (no in-cluster history);
  - in those cases, rely on `minAge`, `minKeep` and `protectLastNDigestsPerRepository`.

### D7 — Rule model

- Every rule evaluates the full repository set independently and emits keep / delete /
  no-opinion per image. Votes are merged; the most conservative wins: any keep → keep;
  else any delete → delete; no opinion → keep. Rule order is irrelevant.
- Count rules (keepLast, semverKeep…) count over the total (or their own selector), never
  over survivors of another rule.
- Pipeline: scope → rule votes → merge → hard protections (can only save) → safeguards
  (can only stop deletions) → plan. Every decision carries its reason; `explain` also shows
  losing votes.
- Legacy `save_*`/`delete_*` kept as aliases translated to rules.
- Rule incompatibility analysis delegated to the implementer (ADR), surfaced as warnings
  or errors both when validating a config file and when installing the chart:
  - static analysis in validation phase 3 (exact/prefix/suffix overlaps, dead rules fully
    vetoed by a keep, keep-all making deletes dead, protectedTags vs explicit delete);
  - dynamic analysis in plan (rules that never won on real data, rules vetoed everywhere),
    since regex overlap is not statically decidable in general;
  - chart surface: `validate` as pre-install/pre-upgrade hook Job (errors block the
    release) and initContainer (P5); warnings in the hook log and in `explain`.

- Closed 2026-12-17: all new rules in v1 (`untagged`, `notPulledSinceDays`, `semverKeep`,
  `keepLastPerStream`, `protectedTags`, `sizeQuota`, `orphanReferrers` off by default,
  annotation/platform filters); provider-data-dependent rules rejected by `validate` where
  the provider lacks the data.
- New subcommand `inventory` (recovered from go/ `mode: inventory`): lists repositories,
  tags, digests, sizes, dates and usage without evaluating rules; JSON or table output.

### D8 + P10 — Duplicates, untag vs delete, untagged manifests

- Duplicate rules only untag; they never delete the manifest. If the provider cannot untag,
  the action is skipped with a warning (nothing deleted). Per-provider support verified in
  `docs/providers/*.md` (P13).
- Decisions are per digest with the D7 conservative merge. Optional `untagSurplusTags`
  (default false) untags, on kept digests, tags that only received delete votes.
- `untagged` deletes an untagged manifest only if no kept index references it and it is not
  in use; referrers stay protected by default (D2).
- A digest that becomes untagged during a run is never deleted in the same run; it is
  evaluated next run and `minAge` counts from when it lost its last tag.

### D23 — Exhaustive plan/apply report and output formats (R2)

- Report produced by both plan (would do) and apply (did), with: header (runId, version,
  binary, provider, referenceTime, config hash, plan hash, mode and missing apply key),
  effective config per repository, usage sources and acknowledgements, per-digest detail
  (tags, size, dates, decision, winning rule and losing votes, concrete usage), planned vs
  executed outcome in apply (deleted, untagged, noop-404, skipped-changed, failed+error),
  warnings, per repository/registry/global summary with bytes (and whether provider GC is
  needed), and a recovery record per deleted digest/untagged tag including the original
  manifest JSON (limits documented in operations guide).
- JSON is the default everywhere, TTY or not (overrides spec 5.8 "text on TTY"):
  - logs: standard JSON lines (one object per event, slog JSONHandler, Datadog-compatible
    attributes); `--log-format text` is opt-in;
  - report: JSON by default (deterministic, schema-versioned); user may choose
    `--output-format table|markdown`; `--pretty` indents the JSON (still valid for jq).
- Docs include jq recipes (e.g. list deletes, blocked-in-use with workload, per-registry
  totals) so `kubectl logs … | jq` is readable.
- Destinations: stdout/file (several formats at once allowed); in Kubernetes a per-registry
  summary ConfigMap (1 MiB limit) and the full report as OCI artifact, HTTPS URL or PVC.
  Never contains secrets (central, tested redaction).
- Notifications (Slack, email, webhooks) deferred to v1.x (generic webhook with Markdown).

### D9 + P1 — Apply authorization

- v1: two mandatory independent keys: `dryRun: false` in the registry scope (policy) and
  `--apply` / `TIDEKEEPER_APPLY=true` (deployment; chart sets it only with
  `apply.enabled: true`). Missing either → plan; the report states which key was missing.
- v1: reviewed flow `plan --output-file plan.json` → human review → `apply --plan-file`
  (hash must match; every digest revalidated before deletion).
- v1.x: automatic in-cluster approval gate (ConfigMap + approved-hash annotation), only if
  requested.
- P1: no third mode needed.

### D10 — License and contributions

- Apache-2.0. DCO (`Signed-off-by`, `git commit -s`) enforced by a CI check. No CLA.

### D11 — Donations

- Platforms: GitHub Sponsors and Buy Me a Coffee.
- Account handles pending: until provided, `.github/FUNDING.yml` keeps commented entries
  and the README omits the "Support the project" links (no broken links).

### D12 — Additional providers

- GCR: no own adapter; `tidekeeper-gar` accepts `*.gcr.io` endpoints (all gcr.io URLs are
  hosted on Artifact Registry as gcr.io repositories, GA — source:
  docs.cloud.google.com/artifact-registry/docs/transition/gcr-repositories, 2026-12-17).
- OVHcloud MPR is Harbor-based (source: ovhcloud.com managed-private-registry page,
  2026-12-17): single `tidekeeper-harbor` binary accepting `provider: ovh | harbor`.
- GHCR in v1: `tidekeeper-ghcr`, REST over net/http (GitHub Packages API; classic PAT with
  read:packages + delete:packages; 30-day restore; public versions >5000 downloads cannot be
  deleted; untag not documented → duplicate rules skipped).
- Quay in v1.x after verifying tag deletion, time-machine expiry and auth options.
- Binaries: acr, ecr, gar (incl. gcr.io), dockerhub, do, harbor (ovh + harbor), ghcr, oci,
  plus all-in-one `tidekeeper`.
- Extension: GitLab Container Registry in v1.x (after source verification); Artifactory,
  Nexus, Gitea/Forgejo, OpenShift, Oracle/IBM/Alibaba/Tencent/Huawei/Scaleway, ECR Public on
  demand. Zot tested against `tidekeeper-oci` from v1.
- Generic OCI caveat: the Distribution API exposes no push/pull dates; age rules use the image
  config `created` (build time) and `validate` rejects rules needing missing data.

### D13 — Delete permission verification in preflight

- Per registry: granted → ok; denied → fail (apply blocked for that registry, plan allowed);
  not verifiable → warn ("delete permission not verified"), apply may proceed.
- During apply the first 403 stops deletions for that registry (`failed` in the report,
  partial-success exit code).
- Optional strict mode `requireVerifiedDeletePermission: true` turns "not verifiable" into fail.
- Per-provider mechanism table is preliminary; each row must be confirmed with sources in
  `docs/providers/*.md` before implementation.

### D14 — External usage sources

- v1: `protectedReferences` (by `repo:tag`, digest or repository pattern; tags resolved to
  their current digest each run; unresolvable → repository blocked, P12) and
  `externalUsageSources` (file, HTTPS, OCI; same JSON format as `collect`; `maxAge`;
  stale/missing → fail-closed).
- v1: `UsageSource` plugin interface defined, not implemented.
- v1.x: native sources (Cloud Run, Azure Container Apps, ECS/Fargate) on demand; meanwhile
  read-only example scripts in `examples/external-usage/` generate snapshots with official CLIs.
- Docs: README "what it does not do", `docs/guides/external-usage.md`,
  `docs/reference/usage-snapshot.md` (from its JSON Schema), configuration reference, the
  report's fixed warning, and the `tidekeeper-setup` skill question.

### P3 — Shared cluster definitions

- Config accepts inline `clusters:` or `clustersFrom: <file>`, never both in the same file.
- Chart: clusters defined once in `values.clusters` and injected into every provider config.
- `validate` checks every referenced cluster exists; the shared file's hash is part of the
  config hash; `explain` shows each cluster's origin (inline, shared file, values).

### P14 — Removing every barrier needs a second acknowledgement

- Safeguards have non-zero defaults (values fixed in an ADR; indicative: `minKeep: 3`,
  `minAge: 7d`, `maxDeletePercent: 50`, bounded `maxDeletePerRun`); each can be lowered alone.
- If a scope ends with no barrier at all (`protectInUse: false` and every safeguard zero or
  unlimited), validation phase 3 requires `acknowledgeNoSafeguards` with its own reason
  (distinct from `allowDeletingInUse`); otherwise it fails (exit code, chart `fail`).
- With it, every plan/apply warns and records it in the report.

### Legacy catalog inventory (verified 2026-12-17 against code and tests)

- rr/ (`acr.py`, `tests/_test_*.py`, 79 expected JSON cases) and go/
  (`buildStrategyCandidates`, `acr_inventory_strategies_test.go`) share the same 17
  keep/delete pairs (34 strategies): all; by_tags (exact list); by_tags_regex;
  by_tags_with_prefix; by_tags_with_suffix; after/before date × created_on/last_updated_on;
  larger/smaller than (rr spells `large_than`/`small_than`); newest/oldest by quantity;
  newest/oldest duplicates × created_on/last_updated_on.
- rr-only: `save_by_retention` (keep N), `save_by_retention_by_tags` (keep N among tags in
  `tags_afected`), `delete_all_images_by_tags`, `check_in_cluster`.
- go-only: `olderThanDays`, `repositoryRegex`, `tagsAffected`, `safety.deleteAll`,
  `safety.deleteAllByTags`, `validateInUse`, `mode: inventory`, override reporting.
- Semantics to preserve: date boundaries are exclusive (go tests
  `*_boundary_is_exclusive`); invalid regex and missing required parameters are errors.
- Both spellings (`large_than`/`larger_than`, `small_than`/`smaller_than`) accepted as
  aliases; all 34 + rr-only names map to new rules; parity tests use rr expected JSON and
  the go table, adapted.

## New requirements raised during grilling

### R1 — Agent skills for guided setup (raised 2026-12-17)

The repository ships a path with agent skills that interview the user (grilling style)
to install and configure tidekeeper. Initial proposal, to be settled as D22:

- Location: `skills/` at repo root, one directory per skill with `SKILL.md`
  (Agent Skills format), installable into Claude Code / OpenCode and similar agents.
- Candidate skills: `tidekeeper-setup` (end-to-end interview producing config + chart
  values), `tidekeeper-auth` (per provider/authType steps), `tidekeeper-rules`
  (translate retention intent into rules), `tidekeeper-troubleshoot` (read plan,
  preflight and logs output).
- Single source of truth: auth steps and rule catalog come from the same content as
  `docs/auth/`, `docs/reference/` and the `init` wizard; no duplicated prose.
- Every artifact a skill produces is checked with `tidekeeper validate` (phases 1-4)
  before being written; skills never run `apply` and never handle secret values.
- Tests: scripted answer fixtures per skill whose generated configs must pass `validate`.
- Phase: authored with F10 (wizard), finished in F12 (docs).

### R3 — Liability disclaimer (raised 2026-12-17)

Explicit notice that neither the project nor its contributors are liable for damage caused by
misconfiguration, bugs in tidekeeper, or failures/behaviour changes in provider APIs, libraries
or SDKs. Builds on Apache-2.0 sections 7 (Disclaimer of Warranty) and 8 (Limitation of
Liability), which remain the binding text.

- Surfaces: README ("Disclaimer" section), `docs/operations.md`, `SECURITY.md` pointer, chart
  `NOTES.txt` and chart README, `init` wizard and setup skill (shown before generating a
  config), `--help`/`--version` footer, and a `disclaimer` field in every plan/apply report.
- Approved wording (2026-12-17):

  > **Disclaimer.** tidekeeper deletes data from container registries. It is provided
  > "AS IS", without warranties or conditions of any kind (see sections 7 and 8 of the
  > Apache License 2.0). Neither the project nor its contributors are liable for any loss
  > or damage arising from its use, including damage caused by misconfiguration, defects in
  > tidekeeper, or failures or behaviour changes in provider APIs, third-party libraries or
  > SDKs. Always run `plan` before `apply` and test policies on non-production registries.
  > Before deleting anything, put a well-planned recovery mechanism in place: backups or
  > replicas of the images you cannot afford to lose, and/or a soft-delete feature with a
  > retention window long enough to notice mistakes, and the ability to rebuild and push
  > any image on demand.
- `docs/operations.md` lists, per provider, the native soft-delete/restore capabilities and
  their windows (each verified with sources; e.g. GHCR 30-day restore) and how to rebuild
  and re-push an image from the recovery record in the apply report.
- Not legal advice; the owner may have it reviewed by a lawyer.

## Owner action items (to deliver as a full checklist at the end of the grilling)

Accounts to create/open and things to buy, as known so far:

- GitHub organization `eighthlayerlabs` (reserve now).
- Docker Hub namespace `eighthlayerlabs` (optional mirror; GHCR is the primary registry).
- GitHub Sponsors profile (owner account to confirm: personal or org).
- Buy Me a Coffee account.
- Optional domain(s) for docs/vanity module path (e.g. `tidekeeper.dev`), decided before F1
  if the module path should use it.
- Artifact Hub repository registration for the chart (after first chart release).
- Coverage badge service (e.g. Codecov) if chosen in F1; Go Report Card and OpenSSF
  Scorecard need no account; cosign keyless signing uses GitHub OIDC (no account).
- Branch protection, DCO app/check and secret scanning enabled on the repo.

## Pending

- D22 — agent skills shape (see R1), to settle in F10.
- (P1, P2, P7, P10 closed together with D9, D5, D6, D8.)

## Evidence

Prototype sizes (linux/amd64, `CGO_ENABLED=0 -trimpath -ldflags='-s -w'`, Go 1.26.3):

| Prototype | Size | External modules |
|---|---|---|
| stdlib only | 6.2 MB | 0 |
| ACR: azidentity + Distribution API over net/http | 8.5 MB | 12 |
| ACR: azidentity + azcontainerregistry (beta) | 8.6 MB | 13 |
| ECR: aws-sdk-go-v2 config + service/ecr | 9.3 MB | 15 |
| GAR: official SDK (gRPC) | 16.2 MB | 33 |
| GAR: x/oauth2/google + REST | 6.6 MB | 2 |
| DigitalOcean: godo | 7.3 MB | 6 |
| Docker Hub / OVH-Harbor: REST only | ~6.2 MB | 0 |
| client-go | 25.9 MB | 35 |
| Common binary (everything) | 49.9 MB | 96 |
