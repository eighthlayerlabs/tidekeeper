# 0016. Exit codes

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec D16)

| Code | Meaning |
|---|---|
| 0 | Success (plan computed or apply completed for every selected registry) |
| 1 | Internal error |
| 2 | CLI usage error |
| 10 | Validation phase 1 failed (input) |
| 20 | Phase 2 failed (schema) |
| 30 | Phase 3 failed (semantics) |
| 40 | Phase 4 failed (credentials, offline) |
| 50 | Phase 5 failed (run coherence) |
| 60 | Phase 6 failed (preflight) for every selected registry |
| 70 | Phase 7 failed (apply safety) for every selected registry |
| 80 | Partial success: at least one registry failed or was blocked, at least one succeeded |
| 90 | Every selected registry skipped because its lock was held |
| 91 | Interrupted by signal after graceful shutdown (ADR 0027) |

Within multi-registry runs, per-registry outcomes are always in the report; the process code
summarises them. Phases 1-5 are global and abort before any registry is processed.
