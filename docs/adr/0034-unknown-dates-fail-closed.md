# 0034. Unknown dates never make a manifest deletable

- Status: accepted
- Date: 2026-12-22
- Deciders: implementer (spec 3.3 fail-closed); reviewed and accepted by the owner on 2026-12-22
- Related: ADR 0008, 0017, 0023, 0033

## Context

Before F4 every inventory came from providers that always report dates. Generic OCI
registries do not: the only dates are builder-provided, optional, and reproducible builds set
them to 1970-01-01. A zero `time.Time` compared as infinitely old, so `olderThanDays` matched it
and `minAge` let it through.

## Decision

1. Adapters report a missing, unparsable or non-positive (≤ Unix epoch) date as unknown (zero).
2. Date criteria (`olderThan*`, `createdBefore/After`, `updatedBefore/After`) never match an
   unknown date, in keep and delete rules alike.
3. When `minAge` is set, a removal of a manifest with an unknown creation time is
   `skipped-safeguard` with the reason "creation time unknown".
4. Criteria without dates (tags, counts, sizes, `all`) still apply. Count rules order unknown
   dates as the oldest, with the digest as tie-break (unchanged).

## Consequences

An undated image can still be removed by a count or tag rule when `minAge` is 0 (an explicit
choice that already requires the no-barrier acknowledgement if every safeguard is off, ADR 0023).
With the default `minAge: 7d` it is never removed.

## Alternatives considered

- Failing the registry when dates are missing: blocks every cleanup on registries whose
  builders never record dates, for no safety gain over rule 3.
