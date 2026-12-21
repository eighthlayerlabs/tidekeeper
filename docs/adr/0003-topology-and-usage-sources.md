# 0003. Deployment topology and usage sources

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D2)
- Related: spec 5.1, 5.2, 5.3; ADR 0005, 0014

## Context

A registry is often shared by several clusters. The cleaner must know every consumer's usage.
Clusters may or may not be reachable from a central point, and some are switched off at night.

## Decision

1. The decision engine never talks to clusters. It consumes **usage snapshots**: a versioned,
   serializable JSON document (clusters, workloads, image references, resolved digests,
   `collectedAt`, collector version, checksum).
2. Each registry declares `usageSources`, combinable:
   - `kubernetes` in-cluster (own ServiceAccount) — single cluster topology;
   - `kubernetes` remote, from an explicit allowlist (`clusters`) — hub/pull topology;
   - `snapshot` from file, HTTPS or OCI artifact — push topology, external systems;
   - any mix (hybrid).
3. Subcommand `collect` reads one cluster and publishes its snapshot (stdout, file, OCI
   artifact or HTTPS PUT) — the push agent.
4. Hub/pull is the recommended topology, documented first and covered first by E2E.
5. Optional, per cluster and opt-in: reuse the **last valid snapshot** when the cluster is
   unreachable, only if younger than `maxAge`; always warned and recorded.
6. Only image manifests are evaluated by default. Helm charts, signatures, SBOMs and other
   artifact types are protected unless opted in by artifactType/mediaType.
7. v1.x: Argo CD `Application` usage source (desired images); interface ready in v1.

## Consequences

- Switching topology is configuration, not code. All sources are tested against one snapshot
  contract.
- Snapshot storage reuses the OCI client (no storage SDKs). Native bucket backends are future.
- Missing, stale, mismatched or corrupt snapshots fail closed (registry blocked or images
  `unknown-usage`).
