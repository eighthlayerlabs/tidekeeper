# 0019. Coverage thresholds

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec D19)

- >= 85 % statement coverage in `internal/core`, `internal/config`, `internal/policy`,
  `internal/decision`, `internal/validate`, `internal/authz` and `internal/apply`.
- >= 70 % across all modules.
- Enforced in CI from F2; generated code and `main` packages excluded. Lowering a threshold
  requires a superseding ADR.
