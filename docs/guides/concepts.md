# How tidekeeper works

A few ideas explain almost every decision tidekeeper makes. The animations are drawn from code
(`docs/illustrations/`); the numbered steps play in order and match the panel.

## Deciding

![Rules vote, protections veto, safeguards limit: an old image in use stays](../assets/illustrations/decide.gif)

Rules only propose. Anything in use, unknown, protected or locked is vetoed; safeguards then cap
what is left. Every decision in the plan names the rule or protection that won
(`explain --digest` narrates it). Details: ADR 0008 (rule model) and 0023 (safeguards).

## Safeguards

![Rules propose; minAge and minKeep keep some; circuit breakers cap the share; the rest goes](../assets/illustrations/safeguards.gif)

`minAge` and `minKeep` save individual images; `maxDeletePercent` and `maxDeletePerRun` are
circuit breakers: past them, nothing is deleted in that repository or run (ADR 0023).

## Failing closed

![A cluster that does not answer makes its images unknown-usage instead of unused](../assets/illustrations/fail-closed.gif)

A consumer that cannot be read is never treated as a consumer that uses nothing. See
[cluster access](cluster-access.md) for preflight, `lastSnapshot` and
`acknowledgeUnmonitoredClusters`.

## Multi-arch images

![A kept index keeps its children; an old index is deleted before its children](../assets/illustrations/indexes.gif)

## Signatures, SBOMs and attestations

Referrers are artifacts, not images: rules leave them alone unless their type is listed in
`artifactTypes` (ADR 0003). The one rule meant for them is `delete: {orphanReferrers: true}`.
It selects referrers whose subject is no longer in the repository: an OCI `subject`, or the
digest in cosign's `sha256-<digest>.sig`/`.att`/`.sbom` tags. Those referrers are evaluated by
that rule only, so an age rule next to it never reaches a live image's signature (ADR 0047).
Where a provider deletes referrers with their subject (Harbor, ACR), there is nothing to find.

## Time

![One reference time per run, checked against the registry and the API servers](../assets/illustrations/clock.gif)

Every age is measured from one instant fixed at the start of the run, so a plan can be
reproduced and two plans of the same state are identical (ADR 0017).

Next: [applying a plan](apply.md) (two keys, locks) and
[cluster access](cluster-access.md) (pull and push).
