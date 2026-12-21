# Project status and handoff

Last update: 2026-12-21. Read this first when resuming work in a new session.

## Resume prompt

Start a new session in the repository root with:

> Read `docs/status.md`, then the original specification at
> `/Users/gustavo/Documents/work/gus/prompt-rr.md` (local, not in the repo). Check the first
> CI runs on GitHub, then continue with F4.

## Where we are

| Phase | Status |
|---|---|
| F0 research, grilling, design | done (`docs/design.md`, `docs/adr/`, `docs/providers/`, `docs/research/`, `docs/grilling-log.md`) |
| F1 repository skeleton, toolchain, CI | done |
| F2 core: rules, decision, config, plan, logs | done |
| F3 validation phases 1-5, `validate`, `explain` | done |
| F4 generic OCI adapter + integration tests against `registry:3` | **next** |
| F5-F12 | pending (spec phases; `docs/design.md` §11) |

Repository: <https://github.com/eighthlayerlabs/tidekeeper>, **private**, branch `main`, pushed
2026-12-21. Commits are signed off (DCO) as `Gustavo Esteban Borragán <eighthlayerlabs@proton.me>`
(owner choice: real full name). `gh` is authenticated on the owner's machine.

## First thing to check

The push triggered the CI workflows (`ci`, `codeql`, `scheduled`, `scorecard`) for the first
time; they were only validated with actionlint before. Check them with
`gh run list --limit 10` and fix failures before starting F4. Expected rough edges: first
`make dev-image` build time in CI, Trivy DB download, Scorecard/CodeQL on a private repo
(Scorecard publishing may not apply to private repos).

## How to work

- Everything runs in the dev container: `make help`, `make test-unit`, `make lint`, `make cover`,
  `make deps`, `make vuln`, `make validate-config`, `make demo`.
- `hack/dev.sh <cmd>` runs any command in the container; `hack/tk <args>` runs the all-in-one
  binary preserving its exit code.
- Verify before claiming: run the commands and show real output. Test shell recipes in zsh with
  a simulated terminal (`script -q /dev/null zsh -c '...'`); quote jq filters for zsh.
- Keep commits bisectable: check every new commit builds and tests in a git worktree.
- Never touch real registries or clusters: only `registry:3` in a container and kind
  (`kind-*` contexts). No real identifiers in the repo; run gitleaks on history before pushing.
- Push only after showing the owner what goes out.

## Owner decisions not yet in ADRs

- F2: delete rules by tags only delete a digest when every tag matches; partial matches become
  untag candidates (`untagSurplusTags`). Legacy `save_*` needs `allowDeleteAll`; tag-only delete
  rules need `allowDeleteAllByTags`. Environment overrides can only tighten safeguards.
- F3: with `protectInUse`, a registry needs a usage source or `acknowledgeUnmonitoredClusters`.
  Only `snapshot: {file}` sources work until F7; others fail closed. `--registry` limits
  phases 4-5 to that registry. The all-in-one binary stays in the root module until F5.
- Liability disclaimer approved (R3, ADR 0031). Agent skills (R1) to be settled as D22 in F10.

## Open questions for the owner

- Accounts to open (owner said "wait"): GitHub Sponsors, Buy Me a Coffee, Artifact Hub (F12),
  optional domain, optional Codecov. Details in `docs/grilling-log.md`, "Owner action items".
- When to make the repository public (recommended after F4 or F5).
- Repository settings still to configure: branch protection, required DCO check, secret
  scanning with push protection, private vulnerability reporting, `@eighthlayerlabs/maintainers`
  team for CODEOWNERS.

## Known pending items

- `explain --schedules` and Go/Helm validation parity: F11.
- Cron expressions in config: F8.
- Text log colors: not implemented (plain text).
- Nested Go modules per SDK adapter (ADR 0029): first needed in F5; check `go mod tidy` and
  `go install` behaviour with `go.work` then.
