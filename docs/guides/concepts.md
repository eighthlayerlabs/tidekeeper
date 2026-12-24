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

![A kept image keeps its signature and SBOM; with orphanReferrers, those of a deleted image follow it](../assets/illustrations/referrers.gif)

Referrers are artifacts, not images: rules leave them alone unless their type is listed in
`artifactTypes` (ADR 0003). Their subject is an OCI `subject`, or the digest in cosign's
`sha256-<digest>.sig`/`.att`/`.sbom` tags.

- **A kept image keeps its referrers**, whatever selected them (reason `subject`), so an
  admission policy that requires a signature keeps working (ADR 0048).
- **`delete: {orphanReferrers: true}`** selects referrers whose subject is gone, or is deleted
  by the same plan. Those referrers are evaluated by that rule only, so an age rule next to it
  never reaches them (ADR 0047). `apply` deletes the image first, and each referrer only once
  its subject is gone.
- **Listing:** the generic OCI adapter asks the referrers API, or the `sha256-<digest>` tag
  schema, for the referrers of every manifest; Docker Hub asks the API only. Where a provider
  deletes referrers with their subject (Harbor, ACR), there is nothing to find.

## Time

![One reference time per run, checked against the registry and the API servers](../assets/illustrations/clock.gif)

Every age is measured from one instant fixed at the start of the run, so a plan can be
reproduced and two plans of the same state are identical (ADR 0017).

Next: [applying a plan](apply.md) (two keys, locks) and
[cluster access](cluster-access.md) (pull and push).
