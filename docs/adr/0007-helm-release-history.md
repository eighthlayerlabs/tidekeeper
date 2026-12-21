# 0007. Helm release history as an opt-in usage source

- Status: accepted
- Date: 2026-12-17
- Deciders: owner (grilling D6, P7)

## Context

Helm stores release revisions in Secrets. Rollbacks beyond the live cluster state may target
images already deleted. Kubernetes RBAC cannot restrict Secret access by label or wildcard
name, so reading them grants access to every Secret in the namespace.

## Decision

1. Default: secrets are never read; rollback targets outside the live state are not protected.
   Every plan/apply emits one fixed warning (no tooling detection or adaptation).
2. Opt-in `helmReleases` source per cluster and namespace list; protects images in all or the
   last N stored revisions; supports the Secret and ConfigMap Helm storage drivers. Secret
   access requires an acknowledgement with a mandatory reason, warned every run.
3. Privilege separation: the chart runs a dedicated `collect --source helm` workload with its
   own ServiceAccount and namespaced Roles, publishing an images-only snapshot. Decoded release
   content is never logged or persisted beyond image references. Unreadable when enabled →
   fail closed.
4. New optional safeguard `protectLastNDigestsPerRepository`.
5. Documentation explains when the source helps (Helm CLI, Flux `HelmRelease`) and when it
   does not (Argo CD, Flux Kustomization, kubectl, Kustomize), recommending `minAge`,
   `minKeep` and `protectLastNDigestsPerRepository` instead.
