# How tidekeeper works

Four ideas explain almost every decision tidekeeper makes. The diagrams are drawn from code
(`docs/illustrations/`); the numbers in each scene match its steps.

## Deciding

![Rules vote, protections veto, safeguards limit: an old image in use stays](../assets/illustrations/decide.svg)

Rules only propose. Anything in use, unknown, protected or locked is vetoed; safeguards then cap
what is left. Every decision in the plan names the rule or protection that won
(`explain --digest` narrates it). Details: ADR 0008 (rule model) and 0023 (safeguards).

## Failing closed

![A cluster that does not answer makes its images unknown-usage instead of unused](../assets/illustrations/fail-closed.svg)

A consumer that cannot be read is never treated as a consumer that uses nothing. See
[cluster access](cluster-access.md) for preflight, `lastSnapshot` and
`acknowledgeUnmonitoredClusters`.

## Multi-arch images

![A kept index keeps its children; an old index is deleted before its children](../assets/illustrations/indexes.svg)

## Time

![One reference time per run, checked against the registry and the API servers](../assets/illustrations/clock.svg)

Every age is measured from one instant fixed at the start of the run, so a plan can be
reproduced and two plans of the same state are identical (ADR 0017).

Next: [applying a plan](apply.md) (two keys, locks) and
[cluster access](cluster-access.md) (pull and push).
