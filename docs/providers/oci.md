# Generic OCI registries (OCI Distribution Specification)

> Research status: partial (spec, docs and source code reviewed). Consulted: 2026-12-17. Adapter
> implemented in F4 (2026-12-22) and tested against `registry:3` (distribution v3.1.4); see
> [Implementation](#11-implementation-f4) and [ADR 0033](../adr/0033-oci-adapter-and-discovery.md).
> Every factual statement links to official documentation. Statements that could not be
> confirmed from an official source are marked **UNVERIFIED** and must not drive
> implementation until confirmed.

**Scope:** the `tidekeeper-oci` adapter speaks only the OCI Distribution Specification, the latest release being
v1.1.1 (2025-01-29) [1][2]. Covered implementations:

- distribution/distribution v3.1.4, the `registry:3` image used in tests [3][4]
- Zot v2.1.24 [5]
- any other spec-compliant registry

`[n]` = entry *n* in [Sources](#sources), all consulted 2026-12-17. "Source code" citations describe code at the
named tag, not a documented contract. Note that the spec's `main` branch already differs from v1.1.1: for example,
`main` says `Docker-Content-Digest` "MUST" be present where v1.1.1 says "SHOULD" [1][6]. Implement against v1.1.1.

## Summary

| Topic | Answer | Source |
|---|---|---|
| Recommended client approach | `oras.land/oras-go/v2` (v2.7.1) for the Distribution API and token auth. The Harbor/vendor adapters stay on stdlib. | [7][8] |
| Delete granularity | Delete by digest: OPTIONAL in the spec (202, or 400/405 when disabled). Delete by tag (untag): OPTIONAL (202, or 400/405). distribution v3 supports both when deletes are enabled. Zot deletes "by tag or by digest". | [1][9][5c] |
| Space reclaimed | After registry GC. distribution: offline `registry garbage-collect`. Zot: inline GC, enabled by default. | [10][5c] |
| Last pull date exposed | **No.** The spec defines no push or pull timestamps. Only optional build-time fields exist (config `created`, annotation `org.opencontainers.image.created`). | [1][11][12] |
| Delete permission verifiable without side effects (D13) | **Partial.** With Bearer token auth, request scope `repository:<name>:delete` and inspect the granted actions in the JWT `access` claim. Tokens are "client-opaque" per spec, so this is a heuristic. Opt-in fallback: DELETE a non-existent synthetic digest. | [13][14][9] |
| Native soft delete / restore | Not in the spec. No restore after GC. | [1][10] |
| Preferred auth type | `basic` (sent through the registry's Bearer token flow when the registry challenges) over TLS, or `client-cert` (mTLS). `docker-config` with inline credentials only. | [13][15][16] |

## 1. Go SDK and no-SDK alternative

**Required subset:** tags list, manifest GET/HEAD/DELETE, referrers with tag-schema fallback, and token auth.

| Option | Version (2026-12-17) | Binary / modules (project baseline, linux/amd64 `-s -w`) | Direct deps | Notes |
|---|---|---|---|---|
| stdlib `net/http` | Go stdlib | 6.2 MB / 0 | none | You must write by hand: `WWW-Authenticate` parsing, token fetch and caching per scope, `Link` parsing, digest verification, referrers fallback and tag-schema maintenance, and SSRF/size hardening. |
| `oras.land/oras-go/v2` | v2.7.1 (2026-12-08) [17] | 6.4 MB / 4 | `go-digest`, `image-spec`, `x/sync` [17] | Has `Repository.Tags/Resolve/FetchReference/Delete/Referrers` [7] and `auth.Client` with scopes [8]. Hardening built in: `TagListMaxPages`, `ReferrerListMaxPages`, `MaxMetadataBytes` (default 4 MiB) [7], and `BlockedRealmPrefixes` / `DefaultBlockedRealmPrefixes` against token-realm SSRF [8]. With the referrers tag schema it deletes dangling referrers indexes unless `SkipReferrersGC` is set [7]. |
| `github.com/google/go-containerregistry` | v0.22.1 (2026-09-04) [18] | 6.6 MB / 9 | its go.mod requires `docker/cli`, `moby/moby/*`, `spf13/cobra`, `x/oauth2`, … [18] | Has `remote.List/Head/Get/Delete/Referrers` and `WithPageSize` [19]. `authn.DefaultKeychain` reads docker config and invokes credential helpers [20]. Its module graph is larger, so more go.mod and vulnerability-scan surface. |

- **Maintenance signal:** both repos were pushed to on 2026-12-17. GitHub `open_issues_count` (which includes PRs) was
  11 for oras-go and 162 for go-containerregistry [GitHub API, informational only].
- **oras-go v3:** GitHub has `v3.0.0` (2026-11-01) and `v3.1.0` (2026-12-02) releases. But
  `oras.land/oras-go/v3@v3.1.0` was **not resolvable** through `proxy.golang.org` on 2026-12-17, which still reports
  `v3.0.0-rc.3` as latest. Status: **UNVERIFIED**. Stay on v2 until v3 is resolvable and its migration notes are
  reviewed.
- **Recommendation:** use oras-go v2 for the generic OCI adapter.
  - It costs about +0.2 MB and 4 modules over stdlib, and its whole dependency set is OCI-owned.
  - Token exchange is security-sensitive (realm SSRF, credential scoping, bounded pagination and response sizes), and
    oras-go already handles it.
  - Pass a custom `*http.Client` to `auth.Client`, so that tidekeeper keeps control of TLS, mTLS and timeouts [8].
  - Do not use go-containerregistry: equivalent features, larger dependency graph.

## 2. Naming and structure

- **Repository `<name>`:** must match
  `[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(\/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*`. Many clients limit `host/` + `<name>` to
  255 characters [1].
- **Tag:** at most 128 characters, matching `[a-zA-Z0-9_][a-zA-Z0-9._-]{0,127}` [1].
- **Catalog:** `/v2/_catalog` is **not part of the OCI spec**; it does not appear in v1.1.1 at all [1]. distribution
  has a `catalog` route [21] and Zot documents `GET /v2/_catalog` [5d]. For this reason, tidekeeper must require an
  **explicit repository list** (or prefix plus optional catalog discovery when the registry supports it).
- **Example config (fictitious):**

```yaml
registries:
  - name: lab
    provider: oci
    endpoint: registry.example.com              # host[:port], no scheme
    authRef: {authType: basic, params: {username: ci}, secretRefs: {password: {env: REGISTRY_PASSWORD}}}
    discovery:
      repositories: ["team-a/web", "team-a/api"] # instead of the catalog; exact names
    transport:
      caFile: /etc/tidekeeper/registry-ca.pem   # private CA (optional)
```

(F0 sketched an `insecure` flag and auto-detected capabilities; F4 implemented `transport.plainHTTP` and
`discovery.repositories` instead, ADR 0033.)

## 3. Listing

- **Tags:** `GET /v2/<name>/tags/list` [1].
  - Paging uses `n` and `last`. Results are in lexical order.
  - A `Link` header (RFC 5988, `rel="next"`) MAY be returned, and clients should prefer it over `last`.
  - `n=0` MUST return an empty list without `Link`.
  - Response codes: 200, or 404 (`NAME_UNKNOWN`) for an unknown repository.
- **Manifests:** `GET` / `HEAD /v2/<name>/manifests/<reference>`. Send an `Accept` header with every supported
  manifest/index media type. `Content-Type` identifies the type returned [1].
- **`Docker-Content-Digest`:** SHOULD be present in v1.1.1 [1].
  - Compute the digest from the body on GET and compare it.
  - HEAD has no body, so if the header is missing, fall back to GET.
- **Dates:** the spec has no push, pull or last-modified fields. Available proxies, all OPTIONAL and set by the
  builder (not the registry), so they can be missing or arbitrary:
  - image config `created` (RFC 3339) [11]
  - annotation `org.opencontainers.image.created` ("date and time on which the image was built") [12]
  - Implication: on generic OCI, tidekeeper can apply count/tag-pattern policies, and age policies based on
    `created` only. "Last pulled" policies are unavailable.
- **Sizes:** sum the `size` of config and layers from the manifest, and of each child manifest for an index. Shared
  blobs make this an upper bound on reclaimable space (inference from content-addressed storage [10]).
- **Untagged manifests:** they are not discoverable through the spec. Only tags and referrers are listable [1].
  tidekeeper can manage only what it reaches from tags (including index children) and referrers.
- **Referrers:** `GET /v2/<name>/referrers/<digest>[?artifactType=…]` returns an image index [1].
  - Filtered responses carry `OCI-Filters-Applied: artifactType`.
  - `Link` is used when the list is split across pages.
  - A registry that supports the API MUST NOT return 404.
  - On 404, fall back to the tag `<alg>-<ref>`, e.g. `sha256-<64 hex>`.

## 4. Deletion

- **Spec rules** [1]:
  - "Registries MAY implement deletion or they MAY disable it. Similarly, a registry MAY implement tag deletion, while
    others MAY allow deletion only by manifest."
  - **By digest:** `DELETE /v2/<name>/manifests/<digest>` returns `202`, or `404` if the repository does not exist, or
    `400`/`405` when disabled. Afterwards the digest and "any tag pointing to that digest" return 404.
  - **By tag (untag):** `DELETE /v2/<name>/manifests/<tag>` returns `202`, or `400`/`405` when tag deletion is
    disabled.
- **Referrers housekeeping:** when deleting a manifest that has a `subject` and the referrers API returns 404, clients
  SHOULD remove the entry from the `sha256-<digest>` tag-schema index and push it back. They MAY delete that tag [1].
  oras-go does this on `Delete` [7].
- **Index children:** the spec defines no cascade. A child left without a tag becomes unreachable and is reclaimed only
  by registry-specific GC (distribution `--delete-untagged`, Zot default policy below).
- **Idempotency:** treat `404` with `MANIFEST_UNKNOWN` as already gone. Treat `NAME_UNKNOWN` as a configuration error
  [1].
- **distribution v3.1.4 (`registry:3`):**
  - **Deletes are disabled by default.** Enable `storage.delete.enabled: true` [15], i.e. env
    `REGISTRY_STORAGE_DELETE_ENABLED=true` under the `REGISTRY_<path>` override convention [15].
  - When disabled, and also in pull-through cache mode, DELETE returns `UNSUPPORTED` with **405** (source code [9][22]).
  - **Delete by tag is implemented as `Untag`** and returns 202. An unknown tag gives `MANIFEST_UNKNOWN` (source code
    [9]).
  - Delete by digest also untags every tag pointing at that digest [9].
  - **No referrers API route** (route names: base, manifest, tags, blob, blob-upload, blob-upload-chunk, catalog [21]).
    Clients therefore use the tag schema.
- **Zot v2.1.24:**
  - Documents `DELETE /v2/{name}/manifests/{reference}`, "Delete an image's manifest given a reference or a digest"
    [5d]. Storage docs say an image can be "deleted, either by tag or by digest" [5c].
  - Whether deleting by tag removes only the tag, or the manifest too, is **UNVERIFIED**.
  - Supports the referrers API [5d].
  - "Immutable" tags are implemented with authorization policies and return **403**. A delete by digest bypasses
    tag-based conditions unless `delete` is removed from the policy [5e].
  - `503` is a transient storage failure: "Clients should retry a 503 … rather than treating it as confirmation that
    an image was deleted" [5c].

## 5. Rate limits and errors

- **Spec error codes** [1]: `BLOB_UNKNOWN`, `BLOB_UPLOAD_INVALID`, `BLOB_UPLOAD_UNKNOWN`, `DIGEST_INVALID`,
  `MANIFEST_BLOB_UNKNOWN`, `MANIFEST_INVALID`, `MANIFEST_UNKNOWN`, `NAME_INVALID`, `NAME_UNKNOWN`, `SIZE_INVALID`,
  `UNAUTHORIZED`, `DENIED`, `UNSUPPORTED`, `TOOMANYREQUESTS`.
- **Status codes for errors:** the spec does not tie `TOOMANYREQUESTS` to 429, nor define `Retry-After`. Both are
  **UNVERIFIED**, so handle 429 + `Retry-After` defensively.
- **Warnings:** registries MAY send `Warning: 299 - "…"` headers, at most 4096 bytes in total [1]. Log them (oras-go
  `HandleWarning` [7]).
- **Limits:** none defined by the spec, distribution or Zot docs consulted. Use bounded concurrency and backoff on
  429/502/503/504.

## 6. Native lifecycle / retention policies

- **distribution:**
  - No retention policies.
  - GC is `registry garbage-collect [--dry-run] [--delete-untagged] [--quiet] config.yml`. It is a stop-the-world GC:
    the registry must be read-only or stopped, otherwise uploads can be corrupted [10].
  - `--delete-untagged` removes "manifests that are not currently referenced by a tag" [10]. Whether it spares index
    children and referrers is **UNVERIFIED**, so tests must cover it.
- **Zot** [5b]:
  - Tag retention policies (`storage.retention`) offer: top-N most recently pushed or pulled, pushed or pulled within N
    hours, regex `keepTags`, `deleteUntagged`, `deleteReferrers`, `dryRun` and `delay`.
  - **With no retention policy, all untagged manifests are deleted** unless referenced by indexes or artifacts.
  - Once any `keepTags` policy exists, all non-matching tags are removed.
  - GC is inline and enabled by default. Examples use `gcDelay: 1h` and `gcInterval: 24h`. An on-demand GC endpoint
    exists in the mgmt API since v2.1.24 [5c].
  - Zot tracks push/pull recency internally, since its policies use it [5b]. Whether that data is exposed to clients
    (e.g. through the search/GraphQL extension) is **UNVERIFIED**.
  - Authz-based immutability does not limit retention or sync: they "run inside the registry and are not limited by
    it" [5e].
- **Coexistence:** on Zot, a tidekeeper *untag* is effectively a delayed *delete* (default untagged GC) that skips
  tidekeeper's in-use check at deletion time. If Zot retention is configured, warn about double management. In both
  cases, prefer delete-by-digest after the in-use check over untag.

## 7. Delete permission verification (D13)

- **Bearer token registries** (distribution token auth, Harbor, many others) [13][14][23]:
  1. Read the challenge `WWW-Authenticate: Bearer realm="…",service="…",scope="…"`.
  2. `GET <realm>?service=<service>&scope=repository:<name>:delete` with the configured credentials. Token
     acquisition has no side effects on content.
  3. The token server returns the **intersection** of requested and granted actions. A partial grant "must not be
     considered an error" [13].
  4. In the distribution JWT format, the `access` claim lists `{type, name, actions}` [14]. Decode the payload
     (without trusting it for anything else) and check that `"delete"` is in `actions`.
  - distribution maps HTTP `DELETE` to action `delete` and `GET`/`HEAD` to `pull` (source code [22]).
  - **Caveat:** the token "must comply with the structure described in the Token Authentication Implementation page"
    yet is described as "opaque" and "client-opaque" [13][14]. Non-JWT or encrypted tokens cannot be inspected, and a
    registry may enforce more than the claim shows. Report `partial` when the token is not a decodable JWT.
- **Basic auth with no token flow, or mTLS:** the spec offers no permission introspection.
  - Opt-in probe: `DELETE /v2/<name>/manifests/sha256:<64 zeros>`, a digest that cannot exist. In distribution
    (source code [9][22]), authorization runs first (401/403), then "deletes disabled" (405 `UNSUPPORTED`), then lookup
    (404 `MANIFEST_UNKNOWN`). So 404 means "authorized and enabled", with no state change.
  - Keep it opt-in, because it is a mutating verb that shows up in audit logs. Its behaviour on other registries is
    **UNVERIFIED**.
- **Permission needed for the check:** the same credentials as normal operation.

**Implemented (F6, ADR 0036):** the token-claim check, through a `HEAD` request so no mutating
verb is sent. The opt-in `DELETE` probe above is not implemented.

## 8. Authentication

| tidekeeper type | How it works | Status | Source |
|---|---|---|---|
| `basic` | Username and password. Sent as HTTP Basic when the registry challenges with Basic, or exchanged at the token realm when it challenges with Bearer. distribution `htpasswd` supports bcrypt only and must be used with TLS. | **Preferred** for generic OCI | [13][15] |
| `static-token` | Pre-issued bearer or refresh token (`grant_type=refresh_token` at the OAuth2 token endpoint), or a registry-specific token (e.g. Zot API keys). | Supported | [24][16] |
| `docker-config` | Reads `config.json` `auths.<host>` (`auth` / `identitytoken`). **Credential helpers (`credsStore`/`credHelpers`) need external executables that are absent in distroless images**, so they are unsupported. Use oras-go `credentials.NewFileStore` [25]. Whether it ignores or errors on helper entries is **UNVERIFIED**. | Supported (inline credentials only) | [25] |
| `client-cert` | mTLS: client certificate and key in `tls.Config` on the `http.Client` given to oras-go. Server side: distribution `http.tls.clientcas`/`clientauth`, Zot mTLS. | Supported | [15][16][8] |
| `anonymous` | No credentials. Plain HTTP needs `transport.plainHTTP` with a reason and is accepted only for anonymous access or loopback endpoints (ADR 0033). | Discouraged (blocked unless `allowDiscouragedAuth`) | [15] |

- **Minimum permissions:** registry-specific.
  - In token scopes: `pull` for plan, plus `delete` for apply [22]. Zot authz actions include `read`, `create`,
    `update` and `delete` [5e].
- **Kubernetes:** no annotations. Credentials come from a Secret. Zot also supports OIDC bearer for workload identity
  [16], but tidekeeper support for it is out of scope here.

## 9. Soft delete and recovery

- **No soft delete in the spec.** Recovery from tidekeeper's record:
  1. `PUT /v2/<name>/manifests/<digest>` with the original bytes and `Content-Type`.
  2. Re-tag with `PUT …/manifests/<tag>`, or with `?tag=` when supported [1].
  3. Needs push permission.
  4. It works only while the blobs still exist, i.e. before GC. A registry MAY reject the manifest with
     `MANIFEST_BLOB_UNKNOWN` when blobs are missing [1].
  5. Restore index children before the index, and restore referrers (signatures) only if their manifests were also
     recorded.
  6. On registries without the referrers API, rebuild the `sha256-<digest>` index (oras-go does this on push [7]).

## 10. Open questions

- Zot delete-by-tag semantics (untag or delete manifest): confirm with a test against `ghcr.io/project-zot/zot`.
- Whether `registry garbage-collect --delete-untagged` handles index children and referrers safely: not covered yet
  (tidekeeper never runs GC; ADR 0009).
- 429 / `Retry-After` behaviour of common registries: no normative source. oras-go's retry transport honours
  `Retry-After` (seconds) on 429, capped at 3 s, with at most 5 retries (oras-go v2.7.1 `registry/remote/retry`).
- Whether Zot exposes last-pull data to clients (search/GraphQL extension).
- **Answered in F4:** docker config credential helpers: tidekeeper parses `config.json` itself and rejects helper
  entries (oras-go `credentials.NewFileStore` is not used). oras-go v3: still only `-dev` pseudo-versions on the Go
  proxy on 2026-12-22; stay on v2.

## 11. Implementation (F4)

Observed against `registry:3` (distribution v3.1.4, `REGISTRY_STORAGE_DELETE_ENABLED=true`) by
`make test-integration` (2026-12-22):

- The catalog lists repositories; tags are listed with `Link` pagination.
- No referrers API: pushing an artifact with a `subject` makes oras-go create a `sha256-<hex>` tag-schema index.
  tidekeeper excludes those tags from the listing, and reads them to discover referrers: for every listed
  manifest it asks the referrers API and, on a 404, the tag schema (ADR 0048, 2026-12-24). The index itself is
  never planned; oras-go keeps it consistent when a referrer is deleted.
- After retagging, the previous manifest is no longer reachable from any tag and is not listed.
- `DELETE …/manifests/<tag>` removes only the tag (202); repeating it returns 404 `MANIFEST_UNKNOWN` (no-op).
- `DELETE …/manifests/<digest>` removes the manifest and its tags (202); repeating it returns 404 (no-op).
  Deleting an index leaves its children fetchable by digest (no cascade).
- `NAME_UNKNOWN` (404) for a repository that does not exist is reported as an error, not a no-op.

Observed against Zot v2.1.24 (`make zot-up test-zot`, the same suite, 2026-12-24):

- The referrers API answers, so oras-go writes no `sha256-<hex>` tag and referrers are discovered through the API
  (ADR 0048).
- Deletes work without an access policy. Deleting a manifest that an index still references is refused with
  **405 `DENIED`** ("manifest is part of an index image"): `apply` deletes an index before its children, so this only
  happens to a child shared with a kept index, which the plan already protects. The adapter reports it as an
  unsupported operation for that action, not as a permission error that would stop the registry.

Dates: the adapter uses the `org.opencontainers.image.created` annotation, then the image config `created`; missing,
invalid and epoch (≤ 1970-01-01) dates are unknown, and unknown dates never match date rules nor pass `minAge`
([ADR 0034](../adr/0034-unknown-dates-fail-closed.md)).

## Sources

All consulted 2026-12-17.

1. OCI Distribution Specification v1.1.1 — <https://github.com/opencontainers/distribution-spec/blob/v1.1.1/spec.md>
2. OCI Distribution Spec releases — <https://github.com/opencontainers/distribution-spec/releases>
3. distribution — Deploying a registry server (`registry:3`) — <https://distribution.github.io/distribution/about/deploying/>
4. distribution release v3.1.4 (2026-12-08) — <https://github.com/distribution/distribution/releases/tag/v3.1.4>
5. Zot v2.1.24 docs (release 2026-12-06, <https://github.com/project-zot/zot/releases/tag/v2.1.24>):
   - 5a. Home — <https://zotregistry.dev/v2.1.24/>
   - 5b. Retention Policies — <https://zotregistry.dev/v2.1.24/articles/retention/>
   - 5c. Storage (GC, deletion, failure handling) — <https://zotregistry.dev/v2.1.24/articles/storage/>
   - 5d. API reference — <https://zotregistry.dev/v2.1.24/developer-guide/api-reference/>
   - 5e. Immutable Tags — <https://zotregistry.dev/v2.1.24/articles/immutable-tags/>
6. OCI Distribution Specification, `main` branch (unreleased changes) — <https://github.com/opencontainers/distribution-spec/blob/main/spec.md>
7. oras-go v2.7.1 `registry/remote` — <https://pkg.go.dev/oras.land/oras-go/v2@v2.7.1/registry/remote>
8. oras-go v2.7.1 `registry/remote/auth` — <https://pkg.go.dev/oras.land/oras-go/v2@v2.7.1/registry/remote/auth>
9. distribution v3.1.4 source — manifest handlers (`DeleteManifest`) — <https://github.com/distribution/distribution/blob/v3.1.4/registry/handlers/manifests.go>
10. distribution — Garbage collection — <https://distribution.github.io/distribution/about/garbage-collection/>
11. OCI Image Spec v1.1.1 — Image configuration (`created`) — <https://github.com/opencontainers/image-spec/blob/v1.1.1/config.md>
12. OCI Image Spec v1.1.1 — Annotations — <https://github.com/opencontainers/image-spec/blob/v1.1.1/annotations.md>
13. distribution — Token Authentication Specification — <https://distribution.github.io/distribution/spec/auth/token/>
14. distribution — Token Authentication Implementation (JWT, `access` claim) — <https://distribution.github.io/distribution/spec/auth/jwt/>
15. distribution — Configuration (`storage.delete`, env override, `htpasswd`, `http.tls.clientcas`) — <https://distribution.github.io/distribution/about/configuration/>
16. Zot v2.1.24 — Authentication and Authorization — <https://zotregistry.dev/v2.1.24/articles/authn-authz/>
17. oras-go v2.7.1 `go.mod` (via Go module proxy) — <https://proxy.golang.org/oras.land/oras-go/v2/@v/v2.7.1.mod> and <https://pkg.go.dev/oras.land/oras-go/v2@v2.7.1>
18. go-containerregistry v0.22.1 `go.mod` — <https://proxy.golang.org/github.com/google/go-containerregistry/@v/v0.22.1.mod> and <https://pkg.go.dev/github.com/google/go-containerregistry@v0.22.1>
19. go-containerregistry v0.22.1 `pkg/v1/remote` — <https://pkg.go.dev/github.com/google/go-containerregistry@v0.22.1/pkg/v1/remote>
20. go-containerregistry v0.22.1 `pkg/authn` — <https://pkg.go.dev/github.com/google/go-containerregistry@v0.22.1/pkg/authn>
21. distribution v3.1.4 source — API routes — <https://github.com/distribution/distribution/blob/v3.1.4/registry/api/v2/routes.go>
22. distribution v3.1.4 source — app (access records: DELETE→`delete`) and errcode (`UNSUPPORTED`→405) — <https://github.com/distribution/distribution/blob/v3.1.4/registry/handlers/app.go> , <https://github.com/distribution/distribution/blob/v3.1.4/registry/api/errcode/register.go>
23. distribution — Token Scope Documentation — <https://distribution.github.io/distribution/spec/auth/scope/>
24. distribution — OAuth2 Token Authentication (`grant_type` password / refresh_token) — <https://github.com/distribution/distribution/blob/v3.1.4/docs/content/spec/auth/oauth.md>
25. oras-go v2.7.1 `registry/remote/credentials` — <https://pkg.go.dev/oras.land/oras-go/v2@v2.7.1/registry/remote/credentials>

<!-- Reference definitions for the numbered citations above. -->

[1]: <https://github.com/opencontainers/distribution-spec/blob/v1.1.1/spec.md>
[2]: <https://github.com/opencontainers/distribution-spec/releases>
[3]: <https://distribution.github.io/distribution/about/deploying/>
[4]: <https://github.com/distribution/distribution/releases/tag/v3.1.4>
[5]: <https://github.com/project-zot/zot/releases/tag/v2.1.24>
[6]: <https://github.com/opencontainers/distribution-spec/blob/main/spec.md>
[7]: <https://pkg.go.dev/oras.land/oras-go/v2@v2.7.1/registry/remote>
[8]: <https://pkg.go.dev/oras.land/oras-go/v2@v2.7.1/registry/remote/auth>
[9]: <https://github.com/distribution/distribution/blob/v3.1.4/registry/handlers/manifests.go>
[10]: <https://distribution.github.io/distribution/about/garbage-collection/>
[11]: <https://github.com/opencontainers/image-spec/blob/v1.1.1/config.md>
[12]: <https://github.com/opencontainers/image-spec/blob/v1.1.1/annotations.md>
[13]: <https://distribution.github.io/distribution/spec/auth/token/>
[14]: <https://distribution.github.io/distribution/spec/auth/jwt/>
[15]: <https://distribution.github.io/distribution/about/configuration/>
[16]: <https://zotregistry.dev/v2.1.24/articles/authn-authz/>
[17]: <https://proxy.golang.org/oras.land/oras-go/v2/@v/v2.7.1.mod>
[18]: <https://proxy.golang.org/github.com/google/go-containerregistry/@v/v0.22.1.mod>
[19]: <https://pkg.go.dev/github.com/google/go-containerregistry@v0.22.1/pkg/v1/remote>
[20]: <https://pkg.go.dev/github.com/google/go-containerregistry@v0.22.1/pkg/authn>
[21]: <https://github.com/distribution/distribution/blob/v3.1.4/registry/api/v2/routes.go>
[22]: <https://github.com/distribution/distribution/blob/v3.1.4/registry/handlers/app.go>
[23]: <https://distribution.github.io/distribution/spec/auth/scope/>
[24]: <https://github.com/distribution/distribution/blob/v3.1.4/docs/content/spec/auth/oauth.md>
[25]: <https://pkg.go.dev/oras.land/oras-go/v2@v2.7.1/registry/remote/credentials>
[5a]: <https://zotregistry.dev/v2.1.24/>
[5b]: <https://zotregistry.dev/v2.1.24/articles/retention/>
[5c]: <https://zotregistry.dev/v2.1.24/articles/storage/>
[5d]: <https://zotregistry.dev/v2.1.24/developer-guide/api-reference/>
[5e]: <https://zotregistry.dev/v2.1.24/articles/immutable-tags/>
