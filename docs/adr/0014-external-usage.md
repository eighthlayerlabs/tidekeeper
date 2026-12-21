# 0014. Usage outside Kubernetes

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D14)

## Decision

1. v1: `protectedReferences` (repo:tag, digest or repository pattern; tags resolved to their
   current digest each run; unresolvable → repository blocked, ADR 0024).
2. v1: `externalUsageSources` (file, HTTPS, OCI) with the `collect` snapshot format and
   `maxAge`; stale or missing → fail closed.
3. v1: `UsageSource` plugin interface defined, not implemented. v1.x: native Cloud Run, Azure
   Container Apps and ECS/Fargate sources on demand; meanwhile read-only example scripts in
   `examples/external-usage/`.
4. Documentation states everywhere that usage outside declared sources is NOT protected;
   `minAge`/`minKeep` act as a safety net.
