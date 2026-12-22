# 0039. Custom workload kinds, Helm release history and last snapshot reuse

- Status: accepted
- Date: 2026-12-22
- Deciders: owner (ADR 0003, 0005, 0007); implementer (mechanics below)
- Related: ADR 0003, 0005, 0007, 0037, 0038

## Context

ADR 0005 and 0007 accepted three opt-in usage extensions; ADR 0003 accepted reusing the last
valid snapshot of an unreachable cluster. This records how they work.

## Decision

1. **`clusters[].extraWorkloadKinds`**: group, version, plural resource and kind, plus
   `podSpecPaths` (every container kind is read) and/or `imagePaths` (strings). Paths use a
   deliberately tiny language: dot-separated fields, `field[*]` walks an array
   (`spec.workflowSpec.templates[*].container.image`); no filters or recursion. Phase 3
   rejects invalid paths and kinds without paths.
2. Fail closed: a listing error (missing CRD, no permission), a decode error, a non-string
   image or an object where the paths find **no image** makes the collection incomplete. The
   last case can be relaxed with `allowEmpty: true` (warned: a wrong path then hides usage).
   Preflight access review includes every extra resource.
3. **`clusters[].helmReleases`** (namespaces, `revisions` per release, newest first, 0 = all;
   driver `secret` or `configmap`) is read **only** by `collect --source helm`, run with its
   own identity and namespaced Roles, never by plan/apply. The snapshot source is
   `<cluster>/helm`; it is consumed as any snapshot source. The secret driver requires
   `acknowledgeSecretAccess` with a reason (phase 3 fails without it, warns with it).
4. Releases are decoded in memory (base64, gzip bounded to 32 MiB, JSON); only the pod specs
   of built-in workload kinds in the rendered manifest are read and only image references are
   kept. Any undecodable revision fails closed.
5. **`clusters[].lastSnapshot`** (`file` or `oci`, `maxAge` default 1 h): every complete
   collection of a plan/apply run is stored there; when the cluster cannot be read, a complete
   stored snapshot of the same cluster within `maxAge` is reused and the run warns; otherwise
   usage is unknown as before. Phase 3 warns whenever it is configured; preflight downgrades
   the cluster failure to a warning only when the stored snapshot is reusable now. `collect`
   never reuses: an exported snapshot always reflects its own run.

## Consequences

- Verified in kind: a Widget custom resource protects its image; the Helm history protects an
  image no live object references (revision 1 after an upgrade); a fresh last snapshot gives
  the same decisions as the direct read and a stale one gives unknown usage.
- Deployments made while a cluster is unreachable are not seen until it is read again; this is
  the documented cost of `lastSnapshot`.

## Alternatives considered

- JSONPath or CEL for paths: more expressive, harder to review and to bound; not needed for
  the known CRDs (Argo, KEDA, Knative, Tekton).
- Reading Helm Secrets from the main collector: rejected by ADR 0007 (privilege separation).
