# Project status and handoff

Last update: 2026-12-21. Read this first when resuming work in a new session.

## Where we are

| Phase | Status |
|---|---|
| F0 research, grilling, design | done (`docs/design.md`, `docs/adr/`, `docs/providers/`, `docs/research/`, `docs/grilling-log.md`) |
| F1 repository skeleton, toolchain, CI | done (CI workflows validated with actionlint only; repo not pushed yet) |
| F2 core: rules, decision, config, plan, logs | done |
| F3 validation phases 1-5, `validate`, `explain` | done |
| F4 generic OCI adapter + integration tests against `registry:3` | **next** |
| F5-F12 | pending (see spec phases in `docs/design.md` §11) |

All commits are local only and signed off (DCO) with `eighthlayerlabs@proton.me`.

## How to work

- Everything runs in the dev container: `make help`, `make test-unit`, `make lint`, `make cover`,
  `make deps`, `make vuln`, `make validate-config`, `make demo`.
- `hack/dev.sh <cmd>` runs any command in the container; `hack/tk <args>` runs the all-in-one
  binary preserving its exit code.
- Verify before claiming: run the commands, show real output. Test shell recipes in zsh with a
  simulated terminal (`script -q /dev/null zsh -c '...'`): TTY and zsh globbing differ from
  non-interactive runs.
- Keep commits bisectable: check each new commit builds and tests in a worktree.
- Never touch real registries or clusters; only `registry:3` in a container and kind (`kind-*`
  contexts). No real identifiers in the repo.

## Owner decisions not yet in ADRs

- F2: delete rules by tags only delete a digest when every tag matches; partial matches become
  untag candidates (`untagSurplusTags`). Legacy `save_*` needs `allowDeleteAll`; tag-only delete
  rules need `allowDeleteAllByTags`. Environment overrides can only tighten safeguards.
- F3: with `protectInUse`, a registry needs a usage source or `acknowledgeUnmonitoredClusters`.
  Only `snapshot: {file}` sources work until F7; others fail closed. `--registry` limits
  phases 4-5 to that registry.
- Liability disclaimer approved (R3, ADR 0031). Agent skills (R1) to be settled as D22 in F10.

## Open questions for the owner

1. Push to `github.com/eighthlayerlabs/tidekeeper` (org exists, repo not created; private
   recommended for now)?
2. Keep the real name as commit author?
3. Accounts still to open (see `docs/grilling-log.md`, "Owner action items"): GitHub Sponsors,
   Buy Me a Coffee, Artifact Hub (at F12), optional domain, optional Codecov.

## Known pending items

- `explain --schedules` and Go/Helm validation parity: F11.
- Cron expressions in config: F8.
- Text log colors: not implemented (plain text).
- Nested Go modules per SDK adapter (ADR 0029): first needed in F5; check `go mod tidy` and
  `go install` behaviour with `go.work` then.
