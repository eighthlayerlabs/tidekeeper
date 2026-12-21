# 0017. Injectable clock and referenceTime

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec D17, P9)

## Decision

1. All time access goes through a `Clock` interface (real and fake implementations).
2. Each run fixes `referenceTime` = start instant in UTC truncated to the second. Every age,
   date and `minAge` computation uses it, never `time.Now()` mid-run.
3. The plan records `referenceTime`. Same state + same config + same `referenceTime` → same plan
   (byte-identical canonical JSON). `plan --reference-time <RFC3339>` reproduces a past plan;
   `apply` never accepts an override.
4. `apply --plan-file` evaluates the plan's decisions as recorded; revalidation before each
   deletion uses current provider state and current usage.
5. Preflight checks clock skew against the registry `Date` header and the Kubernetes API server;
   skew above 5 minutes fails phase 6.
