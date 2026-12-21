# 0024. Tag references that cannot be resolved to a digest

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec 5.1, P12)

## Decision

Usage is matched by registry + repository + digest. Resolution order for a workload container:
`status.*ContainerStatuses[].imageID` digest → digest in `spec.image` → resolving the tag
against the registry at collection time. If none succeeds (pod not started, registry denied,
tag missing), the whole repository is marked `unknown-usage` for that run and nothing in it is
deleted. Rationale: protecting "every digest the tag ever had" needs history providers do not
expose consistently; blocking the repository is simpler and strictly fail-closed. The report
lists the unresolved reference and the workload that caused the block.
