# 0042. Harbor adapter

- Status: accepted
- Date: 2026-12-23
- Deciders: owner (test against a local Harbor, 2026-12-23); implementer (mechanics)
- Related: ADR 0003, 0004, 0012, 0013, 0018, 0029, 0033, 0034, 0035

## Context

F9 adds the remaining providers. Harbor is the only one that can run locally, so its adapter can
be tested against the real software instead of fixtures built from a specification. The owner
chose a throwaway local Harbor (`make harbor-up`: the official online installer v2.16.0, its
checksum pinned and its Sigstore bundle verified). OVHcloud Managed Private Registry is a managed
Harbor 2.15.1 (`provider: ovh`, an alias). Facts: `docs/providers/harbor.md`, §11 for what was
measured.

## Decision

1. **Layout.** `internal/providers/harbor` in the root module, standard library only (ADR 0029),
   built as `tidekeeper-harbor` and linked into the all-in-one binary. Content operations use the
   Harbor REST API (`/api/v2.0`) with HTTP basic auth. Tag resolution, the ping and usage
   snapshots go through the Distribution API via the `oci` adapter. Every auth type
   (`robot-account`, `oidc-cli-secret`, `basic`) is a username and a secret.
2. **Repositories** are `<project>/<name>`. `<name>` may contain `/` and is encoded twice in API
   paths. Without `discovery.repositories`, every project the credentials can see is listed.
3. **Dates are Harbor's records**, as with ACR: `created` is the artifact's `push_time`,
   `updated` the latest push of the artifact or any of its tags, a tag's dates its `push_time`,
   and `lastPulled` the artifact's `pull_time`. `0001-01-01` (never) and anything at or before
   the Unix epoch are unknown (ADR 0034). Harbor's own retention uses the same push and pull
   times. The image config's `created` (`extra_attrs.created`) is not used: it is missing for
   non-image artifacts and says when an image was built, not when this registry got it.
   Consequence: replication or a re-push resets an artifact's age.
4. **Index children.** Harbor leaves untagged children out of its listings. The adapter fetches
   each missing child by digest, so a pod pinned to a child digest protects its index.
5. **Immutability.** Listings ask for `with_immutable_status`; an artifact holding an immutable
   tag is `Immutable`, which the planner protects. Harbor refuses deleting it, or untagging the
   immutable tag, with 412; deleting a child still referenced by an index also gets 412. A 412
   fails that item with Harbor's message. The delete is atomic (§11).
6. **Delete and untag** use the Harbor API: `DELETE …/artifacts/{digest}`, never a tag (a tag
   would delete the whole artifact; digests are validated first), and
   `DELETE …/artifacts/{tag}/tags/{tag}`. Harbor rejects tag deletion through the Distribution
   API. 404 is a no-op. Space comes back only with Harbor's garbage collection.
7. **Permission check (ADR 0013).** `GET /users/current/permissions` for the repository's project,
   read-only: `artifact:delete` grants; without `tag:delete` untag will fail. The project ID comes
   from the repository listing filtered by exact name, which needs only `repository:list`.
8. **Accessories** (signatures, SBOMs) are not listed: Harbor deletes them with their subject.
9. **OVH** uses the same adapter without OVH-specific defaults. It stays experimental until
   validated against a real MPR with the owner's permission.
10. **Tests.** `make harbor-up` creates the project `demo`, a minimal robot account and the demo
    scenario; `make test-harbor` creates a fresh project, two robots (with and without delete)
    and an immutability rule per run. Contract tests in CI replay responses recorded from it.

## Consequences

- Harbor is the first non-OCI adapter tested against the real software; the README lists it as
  tested against Harbor v2.16.0.
- Pending: warn in `plan` when a project has a native retention policy, flag untag actions that
  Harbor's "GC on untagged artifacts" would turn into deletions, OVH concurrency defaults and a
  2.15.x check.
