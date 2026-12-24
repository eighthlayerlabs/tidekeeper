# Project status and handoff

Last update: 2026-12-24. Read this first when resuming work in a new session.

## Resume prompt

Start a new session in the repository root with:

> Read `docs/status.md`, then the original specification (the owner's local file, not in the
> repo; ask for its path). Check the CI runs of the latest push on GitHub, then continue with the owner checklist
> (`docs/owner-checklist.md`) and the v0.1.0 release.

## Where we are

| Phase | Status |
|---|---|
| F0 research, grilling, design | done (`docs/design.md`, `docs/adr/`, `docs/providers/`, `docs/research/`, `docs/grilling-log.md`) |
| F1 repository skeleton, toolchain, CI | done |
| F2 core: rules, decision, config, plan, logs | done |
| F3 validation phases 1-5, `validate`, `explain` | done |
| F4 generic OCI adapter + integration tests against `registry:3` | done (ADR 0033, 0034) |
| F5 ACR adapter, multi-registry, auth types; nested modules | done (ADR 0035), against spec-shaped fixtures only |
| F6a registry preflight (phase 6), `preflight` command, `plan` integration | done (ADR 0036) |
| F6b cluster and usage source checks in phase 6 (minimal Kubernetes client, kind) | done (ADR 0036) |
| F7a Kubernetes usage collector, tag resolution, plan integration (kind) | done (ADR 0037) |
| F7b `collect` subcommand, OCI/HTTPS snapshot sources, freshness (push topology) | done (ADR 0038) |
| F7c last valid snapshot reuse, `extraWorkloadKinds`, opt-in `helmReleases` | done (ADR 0039) |
| F8a `apply`: two keys, `--plan-file`, phase 7, revalidation, locks (flock, Lease), signals | done (ADR 0040) |
| F8b `run --schedule` (internal scheduler) | done (ADR 0041) |
| F9a Harbor/OVH adapter, tested against a local Harbor v2.16.0 (`make harbor-up`, `make test-harbor`) | done (ADR 0042) |
| F9b GHCR, Docker Hub, DigitalOcean, GAR, ECR adapters, experimental until a sandbox | done (ADR 0043) |
| F10 `init` wizard (`tidekeeper-init`), agent skills (D22) | done (ADR 0044) |
| F11 Helm chart, e2e in kind, `explain --schedules`, liveness | done (ADR 0045) |
| F12 reference docs, operations, release pipeline (dry run signed and verified) | done (ADR 0046) |
| v0.1.0 | **next**: merge the release PR (owner); then the release gate for v1.0 (`docs/owner-checklist.md`) |

Repository: <https://github.com/eighthlayerlabs/tidekeeper>, **public since 2026-12-22**
(private before), branch `main`. Commits are signed off (DCO) as `Gustavo Esteban Borragán <eighthlayerlabs@proton.me>`
(owner choice: real full name). `gh` is authenticated on the owner's machine.

## First thing to check

`gh run list --limit 10`. Now that the repository is public, CodeQL uploads to code scanning
and Scorecard publishes results (both workflows check visibility on every run). F5 added the
contract tests and the `acr` image scan to `ci`.

## How to work

- Everything runs in the dev container: `make help`, `make test-unit`, `make lint`, `make cover`,
  `make deps`, `make vuln`, `make validate-config`, `make demo`.
- `hack/dev.sh <cmd>` runs any command in the container (no Docker socket); `hack/tk <args>`
  runs the all-in-one binary preserving its exit code.
- Local Harbor (owner decision, 2026-12-23): `make harbor-up` (host; installer and data under
  `tmp/harbor/`, port 8090, admin password and robot secret there too), `make test-harbor`,
  `make harbor-down`. Tidekeeper reaches it as `localhost:8080` from the `nginx` container's
  network, because validation allows credentials over plain HTTP only to loopback.
- Local registry: `make registry-up`, `make test-integration`, `make run-local`,
  `make preflight`, `make registry-down`. kind: `make kind-up`, `make test-usage` (creates
  ServiceAccounts and tokens in `tmp/kind/` through `hack/kind-fixtures.sh`, refuses non-kind
  contexts), `make kind-down`. Targets that need it join the registry container's network namespace,
  so `localhost:5000` works the same in the container, on the host and in CI.
- Verify before claiming: run the commands and show real output. Test shell recipes in zsh with
  a simulated terminal (`script -q /dev/null zsh -c '...'`); quote jq filters for zsh.
- Keep commits bisectable: check every new commit builds and tests in a git worktree.
- Never touch real registries or clusters: only `registry:3` in a container and kind
  (`kind-*` contexts). No real identifiers in the repo; run gitleaks on history before pushing.
- Push only after showing the owner what goes out. `main` is protected: work on a branch, open
  a pull request with `gh pr create`, wait for the required checks and merge it (squash or
  rebase, keeping the DCO sign-off).

## Release gate (owner decision, 2026-12-22)

Work continues without any cloud account. Cloud adapters are labelled **experimental** in the
README until validated against the real service. Before the first stable release (v1.0), at
least ACR must be validated in a sandbox subscription (Azure free account: $200 credit for 30
days and one Standard registry free for 12 months, checked 2026-12-22), in two phases, each
with the owner's explicit permission: read-only (record and sanitize fixtures, answer
`docs/providers/acr.md` §10-11), then deletions limited to the sandbox. Credentials stay in a
local file outside the repository (e.g. `~/.config/tidekeeper/sandbox.env`, mode 600).

## Owner decisions not yet in ADRs

- F2: delete rules by tags only delete a digest when every tag matches; partial matches become
  untag candidates (`untagSurplusTags`). Legacy `save_*` needs `allowDeleteAll`; tag-only delete
  rules need `allowDeleteAllByTags`. Environment overrides can only tighten safeguards.
- F3: with `protectInUse`, a registry needs a usage source or `acknowledgeUnmonitoredClusters`.
  `--registry` limits phases 4-5 to that registry. The all-in-one binary moved to `allinone/`
  in F5 (ADR 0035).
- Liability disclaimer approved (R3, ADR 0031). Agent skills (R1) settled as D22 in ADR 0044.
- F4 (implementer ADRs, accepted by the owner on 2026-12-22): `discovery.repositories`, `transport.caFile`,
  `transport.plainHTTP` (anonymous or loopback only), `authType: anonymous` (discouraged) for
  `oci` (ADR 0033); unknown dates never match date rules and are skipped by `minAge`
  (ADR 0034, engine-wide).

## Open questions for the owner

- Accounts to open (owner said "wait"): GitHub Sponsors, Buy Me a Coffee, Artifact Hub (F12),
  optional domain, optional Codecov. Details in `docs/grilling-log.md`, "Owner action items".
- Repository settings configured on 2026-12-22: secret scanning with push protection, private
  vulnerability reporting, Dependabot alerts and security updates, and protection of `main`
  (pull request required, 0 approvals since there is one maintainer, required checks `lint,
  test, build, deps, vuln`, `DCO sign-off`, `dependency review`, `analyze`, branch up to date,
  admins included, no force pushes or deletions). CODEOWNERS names the owner's user account;
  an `@eighthlayerlabs` team can replace it when there are more maintainers (creating teams
  needs `gh auth refresh -s admin:org`).

## Known pending items

- Cloud workload identity (EKS/GKE/AKS tokens) towards remote clusters is not implemented;
  validation rejects `workload-identity` for clusters.
- Text log colors: not implemented (plain text).
- Provider modules use `replace` to the working tree (ADR 0035): `go install …@version` works
  only for `tidekeeper-oci`.
- ACR adapter never contacted a real registry: contract fixtures are synthesized from the
  OpenAPI spec. Open items in `docs/providers/acr.md` §10-11 need a sandbox registry and the
  owner's explicit permission (spec 11.3).
- golangci-lint reports one issue per line: a depguard finding can hide behind another linter's
  finding on the same import line.
- Referrers (ADR 0048): whether Docker Hub has the referrers API, and whether that call counts
  as a pull, is unverified; without it, Docker Hub lists no untagged referrers (a warning).
- Documentation GIFs (owner request, 2026-12-22): done for README, getting started, apply and
  cluster access (`docs/demos/README.md`, `make demos`). New guides with examples get a
  recording in the same style; re-record when command output changes.
- Animated isometric diagrams (owner requests, 2026-12-22: sober style, all animated): seventeen
  behaviour scenes in `docs/assets/illustrations/` (GIF plus static SVG), drawn by
  `docs/illustrations/build.py` (`make illustrations`). Change the scene when the behaviour it
  shows changes.
- `tidekeeper-oci` grew from 5.1 MB to 9.3 MB by linking `net/http` + TLS (oras-go itself
  ≈ 65 KB of code).
