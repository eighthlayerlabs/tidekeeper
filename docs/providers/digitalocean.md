# DigitalOcean Container Registry (DOCR)

> Research status: partial. Consulted: 2026-12-17.
> Every factual statement links to official documentation. Statements that could not be
> confirmed from an official source are marked **UNVERIFIED** and must not drive
> implementation until confirmed.

Bracketed numbers such as [1] refer to the [Sources](#sources) list. Every source was consulted on 2026-12-17.

## Summary

| Topic | Answer | Source |
|---|---|---|
| Recommended client approach | DigitalOcean REST API `/v2/registries/...` over net/http with a bearer token. `godo` v1.258.0 is an acceptable alternative. The legacy `/v2/registry` endpoints are deprecated. | [1], [2], [11] |
| Delete granularity | **Untag:** `DELETE .../tags/{tag}`. **By digest:** `DELETE .../digests/{digest}`, which also removes that digest's tags (per the control-panel docs). | [1], [4] |
| Space reclaimed | **After GC only.** Manual GC puts the registry in read-only mode, with up to a 15-minute wait. Automatic GC is in public preview and has no read-only window. | [1], [4], [7] |
| Last pull date exposed | **No.** Only `updated_at` on tags and manifests. | [1] |
| Delete permission verifiable without side effects (D13) | **No.** No token-introspection endpoint was found. `registry:read` can be checked with a GET; `registry:delete` cannot. | [1], [8], [9] |
| Native soft delete / restore | **No.** None documented. Blobs persist until GC, so a manifest can only be re-pushed before GC runs. | [1], [4] |
| Preferred auth type | `static-token`: a DigitalOcean personal access token with **custom scopes** `registry:read` (plan) plus `registry:delete` (apply), and an expiration set. | [8], [9] |

## 1. Go SDK and no-SDK alternative

- **Official SDK:** `github.com/digitalocean/godo`, latest **v1.258.0**, published Dec 17, 2026 on pkg.go.dev [11].
  - `go.mod` direct requirements: `github.com/google/go-querystring`, `github.com/hashicorp/go-retryablehttp`, `golang.org/x/oauth2` and `golang.org/x/time`. `testify` is test-only [12].
  - Project baseline (2026-12-17, linux/amd64 static `-s -w`): **7.3 MB / 6 modules**.
  - Registry methods:
    - **`RegistriesService`** (multi-registry, `/v2/registries`): `Get`, `List`, `ListByUUID`, `Create`, `Delete`, `DockerCredentials`, `ListRepositoriesV2`, `ListRepositoryTags`, `DeleteTag`, `ListRepositoryManifests`, `DeleteManifest`, `StartGarbageCollection`, `GetGarbageCollection`, `ListGarbageCollections`, `UpdateGarbageCollection`, `GetOptions`, `GetSubscription`, `UpdateSubscription` and `ValidateName` [11], [12].
    - **`RegistryService`**: the same set on the deprecated `/v2/registry` paths, plus `ListRepositories` [11], [12].
    - No repository-delete method was found in godo. tidekeeper does not need one.
  - **GC default:** `StartGarbageCollection` with no request defaults to `GCTypeUnreferencedBlobsOnly` "for backwards compatibility" [12].
- **No-SDK alternative:** plain HTTPS + JSON against `https://api.digitalocean.com` [1], [6].
  - Authentication is a static `Authorization: Bearer` token, with no request signing [1].
  - About six endpoints are needed (§3, §4). The project baseline for a net/http-only client is ≈ 6.2 MB with 0 extra modules, measured for the Docker Hub client and expected to be similar.
  - Cost: implement `links.pages.next` / `page_token` pagination, plus `ratelimit-*` and `retry-after` handling [6].
- **Recommendation:** net/http. There is no security-sensitive signing or identity exchange: the token is used as-is. The API surface is small and stable. godo would add roughly 1.1 MB and 6 modules for no security benefit. If maintainers prefer typed structs, godo `RegistriesService` (not the deprecated `RegistryService`) is an acceptable alternative.

## 2. Naming and structure

- **Account → registries:**
  - Starter and Basic plans allow **1 registry**. Professional allows **up to 10**, with shared storage [5], [7].
  - With more than one registry, legacy `/v2/registry` calls fail with `412 precondition_failed` [2].
- **Registry name** [5]:
  - Globally unique across all DOCR registries.
  - At most 63 characters, lowercase letters, digits and hyphens only.
  - Starts with a letter and ends with a letter or digit.
  - Region is fixed after creation.
  - Validation regex: `^[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$`.
- **Image endpoint:** `registry.digitalocean.com/<registry>/<repository>:<tag>` [2], [10].
- **Repository names:** may contain `/`, which must be URL-encoded as `%2F` in API paths [1].
  - Example: `registry.digitalocean.com/my-registry/team/app` maps to `/v2/registries/my-registry/repositories/team%2Fapp/tags` [1].
  - Repository character rules are not documented on the DOCR pages consulted (**UNVERIFIED**). Apply the generic OCI component rule `[a-z0-9]+(?:[._-][a-z0-9]+)*` as a conservative check.
- **Proposed tidekeeper config:**

  ```yaml
  provider: digitalocean
  registry: my-registry       # ^[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$
  repository: team/app        # URL-escape each request path segment (url.PathEscape)
  ```

## 3. Listing

- **Registries:** `GET /v2/registries` and `GET /v2/registries/{registry_name}` [1].
  - Registry fields include `storage_usage_bytes` and `storage_usage_bytes_updated_at` (computed asynchronously) [1], [2].
- **Repositories:** `GET /v2/registries/{registry_name}/repositoriesV2` [1].
  - Query parameters: `per_page` (1–200, default 20), `page`, and `page_token` (faster; `page` is ignored when it is set).
  - Each entry has `name`, `tag_count`, `manifest_count` and `latest_manifest{digest, tags[], updated_at, compressed_size_bytes, size_bytes, blobs[]}`.
- **Tags:** `GET /v2/registries/{registry_name}/repositories/{repository_name}/tags` [1].
  - Query parameters: `per_page` (1–200) and `page`.
  - Fields:
    - `tag`
    - `manifest_digest`
    - `compressed_size_bytes`
    - `size_bytes`: uncompressed, "calculated asynchronously so it may not be immediately available"
    - `updated_at`
    - `registry_name`
    - `repository`
- **Manifests:** `GET /v2/registries/{registry_name}/repositories/{repository_name}/digests` [1].
  - Fields:
    - `digest`
    - `tags[]`: an empty value means **untagged**. This lets tidekeeper see untagged manifests, which the control panel hides [5].
    - `updated_at`
    - `compressed_size_bytes`
    - `size_bytes`
    - `blobs[]{digest, compressed_size_bytes}`
- **Dates:** only `updated_at` is available. There is **no created or last-pulled timestamp** [1].
- **Pagination:** `links.pages.{first,prev,next,last}` and `meta.total`. The default page size is 20 and the maximum is 200 [6], [1].
- **Multi-arch:** "Manifest lists (for example, multi-arch images) are supported but may not display correctly in the control panel" [5].
  - Whether `/digests` lists index children separately, and how `size_bytes` is computed for an index, is **UNVERIFIED**.

## 4. Deletion

- **Untag:** `DELETE /v2/registries/{registry_name}/repositories/{repository_name}/tags/{repository_tag}` returns `204` [1].
  - The control-panel docs separate deleting tags from deleting digests ("If you want to also remove untagged images, select **Delete this digest from the image history**") [4]. That implies the manifest stays after a tag delete.
- **By digest:** `DELETE /v2/registries/{registry_name}/repositories/{repository_name}/digests/{manifest_digest}` returns `204` [1].
  - "Deleting digests also deletes their associated tags" [4]. That statement comes from the control-panel flow; API equivalence is inferred.
- **Repository delete:** `DELETE /v2/registries/{registry_name}/repositories/{repository_name}` deletes the repository "including all of its tags" [1]. tidekeeper must never call it.
- **Documented responses** for each DELETE: `204`, `401`, `404`, `429`, `500` [1]. A scope failure is presumably `403` (generic API example `forbidden`) [6]. That is **UNVERIFIED** for the registry endpoints.
- **Index deletion semantics (children), referrers and signatures:** **UNVERIFIED**.
- **Space reclaim:** deleting a manifest "may leave layer data that is no longer referenced", and that data is only freed by **garbage collection** [4]. Untagged images count toward storage [7].
  - **Start GC:** `POST /v2/registries/{registry_name}/garbage-collection` (scope `registry:update`) [1], [3].
    - Types: `untagged manifests only`, `unreferenced blobs only`, or `untagged manifests and unreferenced blobs`. The `type` body is documented on the deprecated `/v2/registry/{name}/garbage-collection` [2], and godo sends it on both paths [12].
    - Not documented on the `/v2/registries` page itself [1] (**UNVERIFIED** there).
  - **Manual GC sequence:**
    1. Set the registry **read-only**: no new write-scoped JWTs are issued.
    2. Wait until existing write JWTs expire ("up to 15 minutes").
    3. Scan manifests.
    4. Delete unreferenced blobs.
    5. Record results and lift read-only mode [1], [4].
  - **Monitor GC:** `GET .../garbage-collection` (active), `GET .../garbage-collections` (history), and `PUT .../garbage-collection/{uuid}` with `{"cancel": true}` [1].
    - Status values: `requested`, `waiting for write JWTs to expire`, `scanning manifests`, `deleting unreferenced blobs`, `cancelling`, `failed`, `succeeded`, `cancelled` [3].
  - **Automatic GC (public preview):** continuously cleans up unreferenced layers "without requiring you to manually run garbage collection or put your registry into read-only mode" [7], [4].
    - Partial uploads older than 24 hours become eligible for collection [5].
- **Immutable tags / locks:** none documented for DOCR [5], [7] (**UNVERIFIED** absence).
- **Idempotency:** deleting an object that no longer exists presumably returns `404 not_found` [1]. The responses are documented, but the already-deleted case is not stated explicitly (**UNVERIFIED**).

## 5. Rate limits and errors

- **Per OAuth token:** **5,000 requests/hour** and **250 requests/minute** [6], [1].
  - Headers: `ratelimit-limit`, `ratelimit-remaining`, and `ratelimit-reset` (when the *oldest* request expires; each request has its own one-hour timer) [6].
  - On the burst limit the response is `429` with `retry-after` (seconds) [6].
- **Error body:** `{id, message, request_id?}`. Examples include `unauthorized`, `not_found`, `too_many_requests`, `server_error` and `precondition_failed` (`412` when legacy endpoints meet multiple registries) [1], [2], [6].
- **Budget:** listing tags plus manifests for N repositories costs about `2·N·ceil(items/200)` requests (inferred from the pagination limits). Large registries can approach 250/min, so the client must honour `retry-after`.

## 6. Native lifecycle / retention policies

- **No tag-retention or lifecycle policy engine is documented** [5], [7], [4] (**UNVERIFIED** absence).
- **Untagged cleanup:** GC with an `untagged manifests …` type deletes **all** untagged manifests in the registry [2], [4]. `doctl … garbage-collection start --include-untagged-manifests` is recommended in the docs [4].
- **Coexistence risks:**
  - **Untagged GC overrides tidekeeper.** It is a blanket rule that would remove untagged manifests tidekeeper's policy wanted to keep, including digests pinned by Kubernetes workloads by digest. Whether multi-arch child manifests count as "untagged" is **UNVERIFIED**, and that is a high-impact risk.
  - **Recommendations:**
    - tidekeeper should only ever request `unreferenced blobs only`, and only when explicitly enabled.
    - Users who enable automatic GC should be told it only targets *unreferenced layers* [7].
    - Manual GC makes the registry read-only, which breaks CI pushes for up to roughly 15+ minutes [4]. Off-hours scheduling and an explicit opt-in are required.

## 7. Delete permission verification (D13)

- **No documented token-introspection endpoint** in the public API spec. `/v2/account` returns account information (scope `account:read`), not token scopes [9], [1].
- **`registry:read` is verifiable** with any GET, such as `GET /v2/registries/{registry_name}`.
- **`registry:delete` cannot be verified without a DELETE request** (**UNVERIFIED** that `403` vs `404` on a non-existent tag would distinguish them). Not recommended: it is still a destructive verb.
- **Scope coupling:** custom scopes require their read scope, so `registry:delete` requires `registry:read` [9]. Team-role changes can remove permissions from existing tokens [8].
- **Verdict:** no. tidekeeper should rely on config-declared capability and surface the first `401`/`403` on DELETE as a hard stop.

## 8. Authentication

| tidekeeper type | Mechanism | Status | Minimum permissions | Source |
|---|---|---|---|---|
| `static-token` | DigitalOcean personal access token (`dop_v1_…`) as a Bearer token on `api.digitalocean.com`. | **Preferred.** Use **Custom Scopes**, not the `api:read` / `api:write` aliases, and set an expiration. | **Plan:** `registry:read`. **Apply:** `registry:read` + `registry:delete`. `registry:delete` **also authorises deleting whole repositories and the registry itself** (`DELETE /v2/registries/{name}`), so tidekeeper must hard-code an allow-list of endpoints. **GC (optional):** `registry:update`. | [1], [3], [8], [9] |
| `static-token` (OAuth app token `doo_v1_…`) | OAuth flow tokens. | Supported, but not needed for a CLI or controller. | Same scopes. | [1] |
| `docker-config` | `GET /v2/registries/{name}/docker-credentials` (scope `registry:read`, plus `registry:update` for `read_write=true`), or `doctl registries docker-config [--read-write] [--expiry-seconds N]`. Read-only by default, **non-expiring by default**. The config "contains a DigitalOcean API token" and applies to **every registry** in the account. | **Discouraged.** Whether these credentials can delete via the OCI Distribution API on `registry.digitalocean.com` is **UNVERIFIED**, and they are broader than needed. | n/a | [1], [3], [5], [10], [13] |
| `oidc` / `workload-identity` | — | **Not available.** No OIDC or workload-identity federation for the DigitalOcean API was found. DOKS OIDC settings concern cluster SSO, not API access [3]. (**UNVERIFIED** absence) | n/a | [3], [8] |

- **Kubernetes ServiceAccount annotations/labels:** none for API authentication. DOKS registry integration creates `kubernetes.io/dockerconfigjson` pull secrets with the annotation `digitalocean.com/dosecret-identifier` and the label `digitalocean.com/copy-identifier` [10]. Those are pull secrets, not tidekeeper credentials.

## 9. Soft delete and recovery

- **No soft delete or restore** is documented [1], [4].
- **Recovery from tidekeeper's record** (manifest JSON + tags):
  1. Re-push the manifest with an OCI `PUT /v2/<registry>/<repo>/manifests/<tag>` against `registry.digitalocean.com`, using read-write docker credentials [1], [10].
  2. This works only **before GC removes the blobs**: blobs persist until GC [4].
  3. With automatic GC enabled, the window is undefined (**UNVERIFIED**).
- **Recommendations:**
  - Never trigger GC in the same run as deletions.
  - Document that recovery requires GC to be paused, and that the window closes once GC runs.

## 10. Open questions

1. **GC `type` on the new path:** is the `type` body honoured on `POST /v2/registries/{name}/garbage-collection`? It is documented only on the deprecated path [2], [1]. Confirm from an API docs update.
2. **Multi-arch children and untagged GC:** are index children treated as "untagged" by `untagged manifests only` GC and by `/digests`, and are children removed when an index is deleted? Confirm from DOCR docs or a test on a throwaway registry.
3. **Already-deleted objects:** status code for deleting an object that is already gone (`404`?), and for a missing `registry:delete` scope (`403`?).
4. **OCI DELETE on the registry host:** does `registry.digitalocean.com` accept OCI Distribution `DELETE /v2/<name>/manifests/<digest>`?
5. **Automatic GC:** blob retention window, which affects the recovery window.
6. **Repository name rules:** character rules and maximum length.
7. **Token introspection:** any endpoint, or response header, exposing the current token's scopes.
8. **Pricing discrepancy:** the API example tier `basic` shows `included_repositories: 5` [2], consistent with the pricing page [7]. Starter is 1 repository. Confirm whether repository caps are enforced on push, which matters for tidekeeper only as information.

## Sources

1. DigitalOcean API — Container Registries (`/v2/registries`) — <https://docs.digitalocean.com/reference/api/reference/container-registries/> (markdown: `index.html.md`) — consulted 2026-12-17
2. DigitalOcean API — Container Registry (deprecated `/v2/registry`, incl. GC `type` body and `412` behaviour) — <https://docs.digitalocean.com/reference/api/reference/container-registry/> — consulted 2026-12-17
3. DigitalOcean public OpenAPI specification (per-operation scopes, GC status enum, DOKS OIDC schema). This is the source rendered at <https://docs.digitalocean.com/reference/api/digitalocean/#tag/Container-Registry>. The raw file was read from <https://api-engineering.nyc3.digitaloceanspaces.com/spec-ci/DigitalOcean-public.v2.yaml>. That URL is not linked from the docs page, so treat it as a secondary copy and re-confirm the scopes on the rendered docs. Consulted 2026-12-17.
4. How to Free Up Space in Your Container Registry — <https://docs.digitalocean.com/products/container-registry/how-to/clean-up-container-registry/> — consulted 2026-12-17
5. Container Registry Limits — <https://docs.digitalocean.com/products/container-registry/details/limits/> — consulted 2026-12-17
6. DigitalOcean API — Public APIs (pagination, rate limits, HTTP statuses) — <https://docs.digitalocean.com/reference/api/reference/public-apis/> — consulted 2026-12-17
7. Container Registry Pricing and Features — <https://docs.digitalocean.com/products/container-registry/details/pricing/> , <https://docs.digitalocean.com/products/container-registry/details/features/> — consulted 2026-12-17
8. Create a personal access token (custom scopes, expiration, team roles) — <https://docs.digitalocean.com/reference/api/create-personal-access-token/> — consulted 2026-12-17
9. Scopes for API Tokens and `registry:delete` scope page — <https://docs.digitalocean.com/reference/api/scopes/> , <https://docs.digitalocean.com/reference/api/scopes/registry/delete/> — consulted 2026-12-17
10. How to Use Your Private DigitalOcean Container Registry with Docker and Kubernetes — <https://docs.digitalocean.com/products/container-registry/how-to/use-registry-docker-kubernetes/> — consulted 2026-12-17
11. godo on pkg.go.dev (v1.258.0) — <https://pkg.go.dev/github.com/digitalocean/godo> — consulted 2026-12-17
12. godo source v1.258.0 (`registry.go`, `go.mod`) — <https://github.com/digitalocean/godo/blob/v1.258.0/registry.go> , <https://github.com/digitalocean/godo/blob/v1.258.0/go.mod> — consulted 2026-12-17
13. doctl registries docker-config — <https://docs.digitalocean.com/reference/doctl/reference/registries/docker-config/> — consulted 2026-12-17

<!-- Reference definitions for the numbered citations above. -->

[1]: <https://docs.digitalocean.com/reference/api/reference/container-registries/>
[2]: <https://docs.digitalocean.com/reference/api/reference/container-registry/>
[3]: <https://docs.digitalocean.com/reference/api/digitalocean/#tag/Container-Registry>
[4]: <https://docs.digitalocean.com/products/container-registry/how-to/clean-up-container-registry/>
[5]: <https://docs.digitalocean.com/products/container-registry/details/limits/>
[6]: <https://docs.digitalocean.com/reference/api/reference/public-apis/>
[7]: <https://docs.digitalocean.com/products/container-registry/details/pricing/>
[8]: <https://docs.digitalocean.com/reference/api/create-personal-access-token/>
[9]: <https://docs.digitalocean.com/reference/api/scopes/>
[10]: <https://docs.digitalocean.com/products/container-registry/how-to/use-registry-docker-kubernetes/>
[11]: <https://pkg.go.dev/github.com/digitalocean/godo>
[12]: <https://github.com/digitalocean/godo/blob/v1.258.0/registry.go>
[13]: <https://docs.digitalocean.com/reference/doctl/reference/registries/docker-config/>
