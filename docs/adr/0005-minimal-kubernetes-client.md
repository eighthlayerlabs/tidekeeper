# 0005. Own minimal Kubernetes client instead of client-go

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D4)
- Related: spec 5.1, 5.2, P16; ADR 0003

## Context

client-go adds ~25.9 MB and 35 modules to every binary. The collector only needs read-only
`list` with pagination on a fixed set of kinds, `/version` and SelfSubjectAccessReview.

## Decision

1. `internal/usage` implements a small client over net/http, linked in every binary.
2. Base kinds per cluster: pods, replicasets, deployments, statefulsets, daemonsets, jobs,
   cronjobs, namespaces (get/list). Cost per run = clusters x kinds x pages (`limit` 500,
   `continue`).
3. Opt-in `extraWorkloadKinds` per cluster: group/version/resource plus image JSON paths
   (e.g. KEDA `ScaledJob`, Argo `CronWorkflow`); checked in preflight with
   SelfSubjectAccessReview; missing CRD or permission fails closed; the chart extends the
   ClusterRole accordingly.
4. Authentication: in-cluster ServiceAccount token (re-read on rotation), bearer token file,
   client certificate + CA (stdlib TLS), native cloud tokens only through the identity library
   already linked in that binary (AKS/Entra, EKS/SigV4 presign, GKE/oauth2), kubeconfig `exec`
   plugins only for local runs. Cross-cloud clusters: generic token, `collect` snapshot or the
   all-in-one binary.
5. Signing and identity always via official libraries; nothing security-sensitive is
   reimplemented.
6. Fail closed on unknown API versions, missing fields or decode errors.

## Consequences

- Binaries stay at 6-9 MB. We own decoding structs for a small, stable API surface.
- Contract tests replay real API responses recorded from kind across several Kubernetes
  versions; CI runs E2E against kind.
