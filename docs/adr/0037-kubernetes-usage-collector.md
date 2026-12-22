# 0037. Kubernetes usage collector

- Status: accepted
- Date: 2026-12-22
- Deciders: implementer (F7a; spec 5.1, ADR 0003, 0005, 0024)
- Related: ADR 0036

## Context

Usage protection is the core safety property: an image used by a cluster must never be
deleted unless the configuration explicitly allows it. Spec 5.1 defines usage as running pods
(any phase, every container kind) plus every workload that can run an image, including
Deployments scaled to zero, old ReplicaSets (rollback targets), suspended CronJobs and Jobs.

## Decision

1. `internal/collector` lists, cluster-wide, with the minimal client of ADR 0005: pods,
   deployments, replicasets, statefulsets, daemonsets, jobs and cronjobs (`limit=500` pages,
   consistent reads; an expired continue token restarts the whole list and discards the
   partial result).
2. Every container counts: `containers`, `initContainers`, `ephemeralContainers`, from the pod
   spec or the workload's pod template (`spec.template.spec`,
   `spec.jobTemplate.spec.template.spec`).
3. Digest resolution per container (ADR 0024): the runtime digest in the container status
   `imageID` (`repo@sha256:…`; a bare `sha256:…` is an image config ID and is ignored), the
   digest written in the image reference, otherwise the tag (default `latest`) resolved now
   through the registry adapter (`HEAD`, cached per run). A tag that cannot be resolved is
   recorded as unresolved and blocks its whole repository (`unknown-usage`).
4. Only registries of the configuration are relevant to a plan; references to other registries
   are dropped (an exported snapshot, F7b, keeps them).
5. Any list or decode error (missing pod template, container without image, invalid JSON,
   permission denied) makes the cluster's snapshot incomplete: every registry reading usage
   from that cluster fails closed. An unparsable image reference cannot match a registry and is
   reported as unresolved without blocking anything.
6. Each cluster is collected once per run and shared by every registry (spec 5.1). Offline plans
   (`--inventory-file`) do not contact clusters: their kubernetes sources are unknown and
   nothing in those registries is deleted.
7. Snapshots are sorted and de-duplicated, so the same cluster state gives the same snapshot.

## Consequences

- Verified in kind with workloads that never run an image: all of them protect their images,
  including an init container and a pod stuck pulling; unused images are deleted; a missing tag
  blocks its repository.
- A bare pod that references a tag and already runs is protected through its runtime digest; if
  the tag later moves, a restart may pull a digest that is not protected in this run (pods
  created by controllers are covered by their templates, which resolve the tag).

## Alternatives considered

- Protecting every digest a tag ever had: needs history providers do not expose (ADR 0024).
- Using `node.status.images`: node caches are not usage (spec 5.1).
