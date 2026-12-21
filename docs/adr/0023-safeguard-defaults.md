# 0023. Safeguard defaults and the no-barrier acknowledgement

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling P14); implementer (default values)

## Decision

1. Defaults (binary level, overridable): `minKeep: 3`, `minAge: 7d`, `maxDeletePercent: 50`
   per repository, `maxDeletePerRun: 500` per registry and `5000` global. Exceeding a `max*`
   limit aborts the registry's apply before the first deletion.
2. Each safeguard can be lowered on its own.
3. If a scope ends with no barrier (`protectInUse: false` with `allowDeletingInUse` reason, and
   every safeguard zero or unlimited), validation phase 3 requires `acknowledgeNoSafeguards`
   with a distinct reason; otherwise exit 30 (chart: `fail`). With it, every run warns and
   records it.
