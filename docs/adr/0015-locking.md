# 0015. Per-registry lock: Kubernetes Lease and local file lock

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec D15, P6, P11)

## Decision

1. In Kubernetes: a `coordination.k8s.io/v1` Lease in the release namespace named
   `tidekeeper-<first 10 hex of sha256(provider + "|" + endpoint)>`. Acquire by create, or by
   update with `resourceVersion` when expired (optimistic concurrency). `leaseDurationSeconds:
   60`, renewed every 20 s, `holderIdentity` = `<pod name>/<runId>`, plus annotations with the
   config hash and binary version. Released on exit.
2. Locally: `flock` on `$XDG_STATE_HOME/tidekeeper/locks/<same hash>.lock`
   (fallback `~/.local/state/...`). Supported on linux and darwin.
3. Lock busy → the run does nothing for that registry, reports `skipped-locked` and, if every
   selected registry was skipped, exits with code 90 (not an error).
4. RBAC (P6): the collector ClusterRole stays read-only. A separate namespaced Role grants
   `get, create, update` on `leases` only, bound to the same ServiceAccount. This is the only
   write permission in the chart.
5. P11 (contradictory managers): documented rule "one registry, one manager". Detection within
   a cluster: if the Lease annotations show a different config hash from a previous holder, the
   run warns "registry managed by more than one configuration".

## Consequences

Unresolved, and documented: a local run and an in-cluster run, or runs in two different
clusters/namespaces, cannot see each other's locks, because registries offer no atomic
primitive for an in-registry lock. Mitigation is operational.
