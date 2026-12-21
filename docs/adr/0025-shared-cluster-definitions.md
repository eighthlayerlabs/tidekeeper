# 0025. Shared cluster definitions

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling P3)

## Decision

Config files accept inline `clusters:` or `clustersFrom: <file>`, never both. The chart defines
clusters once in `values.clusters` and injects them into every provider config. `validate`
checks references; the shared file hash is part of the config hash; `explain` shows each
cluster's origin.
