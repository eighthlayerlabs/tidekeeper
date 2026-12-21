# 0032. Agent skills for guided setup

- Status: proposed (shape to be settled as D22 in F10)
- Date: 2026-12-17
- Deciders: owner (R1)

## Proposal

`skills/` with one directory per skill (`SKILL.md`, Agent Skills format): `tidekeeper-setup`,
`tidekeeper-auth`, `tidekeeper-rules`, `tidekeeper-troubleshoot`. Content generated from the
same sources as `docs/auth/`, `docs/reference/` and the wizard. Skills validate every artifact
with `tidekeeper validate`, never run `apply` and never handle secret values. Tested with
scripted answer fixtures.
