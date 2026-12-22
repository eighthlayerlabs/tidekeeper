# 0038. Push topology, snapshot freshness and one owner per registry

- Status: accepted
- Date: 2026-12-22
- Deciders: owner (2026-12-22: one owner per registry, independent collectors, warning on
  long maxAge); implementer (mechanics)
- Related: ADR 0003, 0015, 0036, 0037; spec P2, P6, P11

## Context

Clusters behind private endpoints, authorized IP ranges or firewalls cannot be read by a hub
(pull). ADR 0003 planned a push topology: each cluster publishes its usage and the cleaning
run reads it. Two questions came up: whether several instances need a leader, and how stale a
snapshot may be.

## Decision

1. **`collect --config <file> --cluster <name>`** reads one allowlisted cluster (usually
   `inCluster: true`, from a CronJob inside it) and writes the snapshot to stdout,
   `--output-file`, or a registry with `--publish host/repository:tag`. Only the file's
   registries are kept; their tags are resolved with their credentials. An incomplete snapshot
   is still written (exit 60), so consumers fail closed instead of reusing an older one.
2. **OCI artifact format:** one layer of media type
   `application/vnd.tidekeeper.usage.snapshot.v1+json`, the same value as `artifactType`, empty
   config. Reads check the type, bound the size (64 MiB) and verify the digest. The consuming run
   uses the credentials of the configured registry with that host, or anonymous TLS access for
   other hosts. Pushing needs push permission on that repository only.
3. **Sources:** `usageSources[].snapshot.oci` (explicit host and a tag) and `snapshot.https`
   (TLS 1.2+, no redirects, 64 MiB, 30 s). Offline plans do not fetch them (usage unknown).
4. **Freshness:** default `maxAge` is **1 hour** (was 24 h); phase 3 warns above 6 hours.
   Deployments made after a snapshot (for example a rollback to an image no workload referenced)
   are invisible until the next one: collect every few minutes and plan right after.
5. **No leader for collectors:** each collector writes only its own snapshot (one tag per
   cluster). They never write the same object and need no coordination.
6. **One owner per registry:** exactly one configuration and one scheduled cleaner manage a
   registry. Within one cluster, the Lease of ADR 0015 serializes runs. Across instances there
   is no reliable lock (the Distribution API has no conditional writes); duplicates of the same
   configuration are harmless (revalidation before each deletion, idempotent deletes, F8), and
   two different configurations on one registry are an operator error, documented.
7. Usage snapshots stored in a registry are never evaluated by rules, even if `artifactTypes`
   lists their type.

## Consequences

- Push and pull give the same decisions for the same cluster state (verified in kind).
- Mixed setups are configuration only: reachable clusters by pull, private ones by push.

## Alternatives considered

- A lock object in the registry: not atomic without conditional writes; a false sense of safety.
- A leader election among collectors: unnecessary, they do not share outputs.
