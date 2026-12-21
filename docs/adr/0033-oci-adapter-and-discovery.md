# 0033. Generic OCI adapter: discovery, transport and listing semantics

- Status: accepted
- Date: 2026-12-22
- Deciders: implementer, reviewed and accepted by the owner on 2026-12-22 (F4; spec 4.1 "adaptador OCI genérico obligatorio", 5.4)
- Related: ADR 0004, 0009, 0018, 0020, 0028, 0029; [`providers/oci.md`](../providers/oci.md)

## Context

F4 delivers `tidekeeper-oci` with live listing. The OCI Distribution Specification v1.1 lists
tags and referrers but not repositories (`/v2/_catalog` is a de-facto extension), exposes no
push or pull timestamps, and offers no way to list untagged manifests. Self-hosted registries
often use private CAs, and the local test registry (`registry:3`) speaks plain HTTP without
authentication. The configuration had no place for any of this.

## Decision

1. **Provider interface** (`internal/providers`): `ListRepositories`, `ListManifests`,
   `Delete` (by digest) and `Untag`, returning `deleted | untagged | noop` outcomes and the
   sentinel errors `ErrDenied`, `ErrUnsupported`, `ErrRepositoryNotFound` and `ErrNoCatalog`.
   `providers.Inventory` builds an inventory from any adapter. Any repository failure fails the
   registry's inventory: a registry is never planned from a partial view. Preflight and
   revalidation reads join the interface in F6 and F8.
2. **Repository discovery**: `registries[].discovery.repositories` (exact names, validated in
   phase 3) replaces the catalog; without it the adapter reads the catalog and a registry without
   one fails with a message pointing to `discovery.repositories`.
3. **Transport** (`registries[].transport`), only for providers with the `SelfHosted` capability
   (`oci`, `harbor`): `caFile` adds a PEM bundle to the system roots (phase 4 checks it exists);
   `plainHTTP` is an acknowledgement (reason required, warned on every run), exclusive with
   `caFile`, and allowed only with `authType: anonymous` or a loopback endpoint, so credentials
   never travel in clear text over a network.
4. **`authType: anonymous`** for `oci`, classified *discouraged* (needs
   `allowDiscouragedAuth`). It exists for local test registries and public read-only mirrors.
5. **Listing semantics**:
   - tags are resolved with HEAD, unique digests fetched once, indexes walked level by level
     (children included, depth ≤ 4); an index child missing from the registry is logged and
     skipped;
   - `created` comes from the `org.opencontainers.image.created` annotation, else the image
     config `created`, else unknown (ADR 0034). Indexes without the annotation take their newest
     child's date. Tag and update times mirror `created`;
   - sizes follow ADR 0018 (config + layers; indexes are upper bounds);
   - tags matching the referrers tag schema (`sha256-<hex>`) are excluded, so the referrers
     indexes they name, and the referrers reached only through them, are never planned;
   - a config without media type is an unknown artifact
     (`application/vnd.tidekeeper.unknown-config`), outside the default image-only scope;
   - untagged manifests not referenced by a listed index are invisible and never planned.
6. **Mutations**: `Delete` resolves the digest and deletes through oras-go's manifest store
   (which keeps the referrers tag-schema index consistent for manifests with a subject); a 404
   is `noop`. `Untag` sends `DELETE /v2/<name>/manifests/<tag>` with a validated tag; a
   `MANIFEST_UNKNOWN` is `noop`, `NAME_UNKNOWN` an error.
7. **Credentials**: basic, static bearer token, docker config (inline `auths` only, parsed by
   tidekeeper; credential helpers are rejected), client certificates. Secrets are read through
   `internal/auth` at client construction and never logged.
8. **CLI**: `plan` lists live registries unless `--inventory-file` is given; `explain` stays
   offline. A new `inventory` subcommand writes the listing in the `--inventory-file` format so a
   plan can be reproduced offline. Registries are listed concurrently up to
   `maxConcurrentRegistries` (default 2); a failing registry does not stop the others.
9. **Tests**: unit tests use an in-memory Distribution server (auth challenges, token flow,
   pagination, 429 with `Retry-After`, deletes disabled, mTLS); `make test-integration` runs
   against `registry:3` and is part of the `scheduled` workflow.

## Consequences

- On generic OCI, age rules only act on images whose builder recorded a date; registries that
  never set one need count or tag rules.
- Retagging silently orphans the previous manifest from tidekeeper's view; registry GC
  (`registry garbage-collect --delete-untagged`) is the operator's tool for those, outside
  tidekeeper (ADR 0009).
- Linking `net/http` and TLS grows `tidekeeper-oci` from 5.1 MB to 9.3 MB; oras-go and the OCI
  modules account for about 65 KB of code (measured 2026-12-22).

## Alternatives considered

- **Catalog only**: rejected; the catalog is not in the spec and is often restricted.
- **Treating unknown dates as the Unix epoch or as "now"**: epoch deletes; "now" makes the
  plan depend on the run time for no data. Unknown stays unknown (ADR 0034).
- **Listing referrers through the referrers API per manifest**: one request per manifest for a
  feature (`orphanReferrers`) not implemented yet; deferred.
- **oras-go `credentials.NewFileStore`** for docker config: needs a file path (secrets may come
  from environment variables) and its handling of credential helpers was unverified; a 40-line
  parser rejects helpers explicitly.
