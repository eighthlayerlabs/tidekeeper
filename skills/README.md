# Agent skills

Skills that let a coding agent (Claude Code, OpenCode and others that read the Agent Skills
format) guide someone through installing and configuring tidekeeper. Copy or link a skill
directory into your agent's skills folder, for example `~/.claude/skills/`.

| Skill | What it does |
|---|---|
| [`tidekeeper-setup`](tidekeeper-setup/SKILL.md) | End-to-end interview that ends in a validated configuration and its setup steps |
| [`tidekeeper-auth`](tidekeeper-auth/SKILL.md) | Choose and set up the authentication for one provider |
| [`tidekeeper-rules`](tidekeeper-rules/SKILL.md) | Turn retention intent ("keep the last 10 releases") into rules |
| [`tidekeeper-troubleshoot`](tidekeeper-troubleshoot/SKILL.md) | Read `validate`, `preflight`, `plan` and log output and explain what to fix |

Every skill follows the same rules (ADR 0032, settled in F10):

- **One source.** Skills point at `docs/auth/`, `docs/guides/` and `examples/`; they do not
  copy them.
- **Validated artifacts.** Configurations come out of `tidekeeper-init -answers`, which writes
  only files that pass validation phases 1-4.
- **No secrets.** Skills ask where a secret lives (`env:NAME`, `file:/path`), never its value,
  and never print or store one.
- **No deletions.** Skills never run `apply` or `run`, and never set `dryRun: false` on their
  own. They stop at `plan`, which the person reviews.

The example answer files under `*/examples/` are checked by `make test-wizard`.
