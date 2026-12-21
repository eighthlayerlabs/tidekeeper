# 0013. Delete permission verification in preflight

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D13)

## Decision

Per registry: granted → ok; denied → fail (apply blocked, plan allowed); not verifiable → warn
and apply may proceed. During apply, the first 403 stops deletions for that registry (`failed`,
partial-success exit code). `requireVerifiedDeletePermission: true` turns "not verifiable" into
fail. The mechanism per provider is documented with sources in `docs/providers/*.md`.

## Consequences

Unverifiable permission never makes a run unsafe: the worst case is not deleting.
