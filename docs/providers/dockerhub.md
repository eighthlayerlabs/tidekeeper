# Docker Hub

> Research status: partial. Consulted: 2026-12-17.
> Every factual statement links to official documentation. Statements that could not be
> confirmed from an official source are marked **UNVERIFIED** and must not drive
> implementation until confirmed.

Bracketed numbers such as [1] refer to the [Sources](#sources) list. Every source was consulted on 2026-12-17.

## Summary

| Topic | Answer | Source |
|---|---|---|
| Recommended client approach | No official Go SDK. Use the Hub REST API (`hub.docker.com`, API version `2-beta`) over net/http for listing and metadata, plus the Registry HTTP API V2 (`registry-1.docker.io`) over net/http for deleting manifests by digest. | [1], [2], [4] |
| Delete granularity | **By digest:** supported in the Registry API, but only for manifests that are untagged or unreferenced; otherwise the registry returns `403`. **By tag / untag:** tag deletion is documented in the UI and for OATs, but the published Hub OpenAPI spec has no `DELETE` route for tags (path **UNVERIFIED**). | [4], [6], [7], [12] |
| Space reclaimed | The UI says it shows "the amount of storage you will reclaim" and that deletion is "forever". Deletions can time out and are retried in the background. The exact timing of the reclaim is **UNVERIFIED**. | [4], [8] |
| Last pull date exposed | **Yes.** Each tag has `tag_last_pulled`, `tag_last_pushed` and `tag_status`. Each per-platform image has `images[].last_pulled`, `images[].last_pushed` and `images[].status`. | [1], [3] |
| Delete permission verifiable without side effects (D13) | **Partial / UNVERIFIED.** `GET /v2/namespaces/{ns}/repositories/{repo}` returns `permissions{read,write,admin}`, but no delete flag. The registry token server returns the intersection of the requested and granted actions, and the documented token example carries an `access[].actions` claim. Docker Hub calls that token opaque, though. | [1], [5] |
| Native soft delete / restore | **No.** No soft delete or restore is documented, and the UI action is "Delete forever". | [8] |
| Preferred auth type | `static-token` using an **Organization Access Token (OAT)** with minimal repository scopes, exchanged at `POST /v2/auth/token`. A PAT (`static-token`) is the fallback for personal namespaces. | [1], [10], [11] |

## 1. Go SDK and no-SDK alternative

- **Official SDK:** none found. The Hub API reference lists only the UI, the API itself and the "Docker Hub CLI tool (currently experimental)" (`github.com/docker/hub-tool`) as resources [1]. It does not mention any Go client library. A Docker-maintained Go SDK for the Hub API is therefore treated as **not available**. Its absence is inferred from that resource list, not from an explicit statement.
- **No-SDK alternative (only option):**
  - **Hub REST API** (`https://hub.docker.com`) [1], [2]:
    - `POST /v2/auth/token` exchanges `{identifier, secret}` for a JWT `access_token` that "expires in 10 minutes" [2]. The secret can be a password, PAT or OAT. For a PAT the identifier is the username; for an OAT it is the organization name.
    - `POST /v2/users/login` is **deprecated** in favour of `/v2/auth/token` [2].
    - Listing endpoints:
      - `GET /v2/namespaces/{namespace}/repositories`
      - `GET /v2/namespaces/{namespace}/repositories/{repository}`
      - `GET /v2/namespaces/{namespace}/repositories/{repository}/tags`
      - `GET .../tags/{tag}`
      - `HEAD` variants of the above [1].
    - Legacy `/v2/repositories/{namespace}[/{repository}]` routes are deprecated [12] and reject OATs with `403 token issued from organization access token is not allowed` [1], [11].
  - **Registry HTTP API V2** (`https://registry-1.docker.io`) [4]:
    - `HEAD/GET /v2/{name}/manifests/{reference}` reads manifests.
    - `DELETE /v2/{name}/manifests/{digest}` deletes a manifest by digest.
    - Bearer tokens come from `https://auth.docker.io/token?service=registry.docker.io&scope=repository:<name>:pull,push,delete` using HTTP Basic credentials [4], [5].
  - **Cost:** two token flows (Hub JWT and registry token), and both need re-acquisition because the Hub JWT lives 10 minutes [2] and the registry token carries `expires_in` [5]. Pagination, `429` handling and JSON decoding are small. No request signing is needed: there is only HTTP bearer and basic auth.
- **Recommendation:** use net/http only. The project baseline for "Docker Hub REST only over net/http" is ≈ 6.2 MB with 0 extra modules (project measurement, 2026-12-17). No security-sensitive signing or identity exchange exists that would justify a library. Reuse tidekeeper's generic OCI Distribution client for the registry side if one exists.

## 2. Naming and structure

- **Hub API addressing:** a repository is addressed as `{namespace}/{repository}`, where the namespace is an organization or user [1].
- **Registry addressing:** the registry name is `<namespace>/<repository>` under `registry-1.docker.io`, for example `/v2/library/ubuntu/` [4].
- **Repository name rules** (Registry API) [4]:
  - Path components match `[a-z0-9]+(?:[._-][a-z0-9]+)*`.
  - Components are separated by `/`.
  - The full name has fewer than 256 characters.
- **Hub API path shape:** separate `{namespace}` and `{repository}` path parameters [1]. That implies exactly two components. Whether Hub allows nested repository paths is **UNVERIFIED**.
- **Namespace (Docker ID / org name) rules:** **UNVERIFIED** (not in the consulted pages).
- **Proposed tidekeeper config:**

  ```yaml
  provider: dockerhub
  namespace: example          # organization or user namespace
  repository: app             # validated with ^[a-z0-9]+(?:[._-][a-z0-9]+)*$
  ```

  - Validate `namespace + "/" + repository` against the registry rule above (< 256 chars) [4].
  - Accept `docker.io/example/app` as an image reference and normalise it to `example/app`.
  - The normalisation of `docker.io` to `registry-1.docker.io` is the registry server shown in [4].

## 3. Listing

- **Repositories:** `GET /v2/namespaces/{namespace}/repositories` [1].
  - Query parameters: `page`, `page_size`, `name` (partial match) and `ordering` (`name`, `last_updated`, `pull_count`, each with a `-` descending variant).
  - Each entry includes `last_updated`, `last_modified`, `date_registered`, `pull_count`, `storage_size`, `is_private` and `status_description` (`active`/`inactive`).
- **OAT listing caveat:** without `scope-repository-list`, an OAT silently receives only **public** repositories, with a normal `200` [1], [11]. tidekeeper must require that scope, or warn, when using an OAT.
- **Tags:** `GET /v2/namespaces/{namespace}/repositories/{repository}/tags` returns `paginated_tags` [1].
  - **Tag fields:** `id`, `name`, `last_updated`, `last_updater`, `last_updater_username`, `creator`, `repository`, `full_size` ("compressed size (sum of all layers) of the tagged image"), `v2`, `tag_last_pulled`, `tag_last_pushed` and `tag_status` (`active`/`inactive`: "whether a tag has been pushed to or pulled in the past month").
  - **`images[]` fields (per platform):** `architecture`, `variant`, `os`, `digest`, `size`, `status`, `last_pulled`, `last_pushed` and `layers[]`.
  - **Missing:** the published schema has **no top-level tag digest field**. Whether a top-level digest (index digest) is returned is **UNVERIFIED**.
  - **Getting the tagged digest:** resolve it with `HEAD /v2/{name}/manifests/{tag}` and read `Docker-Content-Digest` [4].
- **Pagination:** page-number based. Parameters are `page` (starts at 1) and `page_size` (default 10). Responses contain `count`, `next` and `previous` [1]. The maximum `page_size` is **UNVERIFIED**.
- **Multi-arch / indexes:** the Hub tag object exposes per-platform `images[]` [3]. The UI distinguishes "Image index" and "Image" [8].
- **Untagged manifests:** the Hub API has no documented endpoint that lists them (**UNVERIFIED**). The UI "Image Management" view can filter by Tagged / Image index / Image [8].
- **Pull accounting (important):**
  - A manifest `GET` emulates a pull and counts toward the pull limit; `HEAD` does not [9].
  - Multi-arch pulls count one pull per architecture [9].
  - tidekeeper must use `HEAD` only on the registry, so that it does not inflate pull counts or `last_pulled`. Whether `HEAD` updates `last_pulled` is **UNVERIFIED**.
- **Staleness hint:** the UI marks images "not pulled in over 6 months" as **Stale** [8].

## 4. Deletion

- **By digest:** `DELETE https://registry-1.docker.io/v2/{name}/manifests/{digest}` [4].
  - Requires `delete` access to the repository.
  - Responses: `202` (deleted), `401`, `403` ("Access denied. The manifest may still be referenced."), `404` (manifest or repository not found), `405` ("Only digest-based deletion is allowed") and `429`.
  - "Only untagged manifests (or those not referenced by other tags or images) can be deleted. If a manifest is still referenced, the registry returns `403 Forbidden`" [4].
  - **Contradiction:** the same page's example deletes the manifest that `latest` points to [4]. Whether a tagged manifest can be deleted directly is therefore **UNVERIFIED**, and the safe assumption is untag first.
- **By tag / untag:**
  - The UI deletes tags [6]. The OAT reference lists "Tags: list, get, and delete" as supported Hub API operations [11]. The `scope-tag-admin` scope grants "Delete tags", and `scope-image-delete` grants "Delete images and tags through registry endpoints" [11].
  - **The published OpenAPI spec has no `DELETE` on `/v2/namespaces/{namespace}/repositories/{repository}/tags/{tag}`** [1]. The exact route, its status codes, and whether it only untags or also deletes the manifest are **UNVERIFIED**.
- **Index deletion semantics:** in the UI, "Selecting any top-level index also removes any underlying images that aren't referenced elsewhere" [8]. Child handling for a registry-API `DELETE` of an index digest is **UNVERIFIED**.
- **Referrers / signatures:** the Registry API reference documents a subset of the spec and "does not cover the full OCI Distribution Specification" [4]. Referrers API support and the fate of attached signatures and attestations are **UNVERIFIED**. The OAT `scope-tag-read` mentions "attestations" [11].
  - **Implemented (ADR 0048):** the adapter asks `GET /v2/<name>/referrers/<digest>` for every listed manifest and builds referrers from the returned descriptors, with no manifest `GET`. It never falls back to the tag schema, which needs a `GET`. If Hub answers 404, it logs one warning and stops asking. Whether that call counts as a pull is **UNVERIFIED**.
- **Async behaviour:** manifest deletion "may take some time and could return a `500 Internal Server Error`". The system retries in the background, and "You do not need to manually retry" [4], [8]. tidekeeper should treat `500` on DELETE as "possibly succeeded" and re-check with `HEAD` rather than blindly retry.
- **Immutable tags** [7], [1]:
  - Tags covered by immutability rules "cannot be overwritten or deleted" [7]. "Images associated with immutable tags can't be deleted" [8].
  - Settings are visible in `GET /v2/namespaces/{namespace}/repositories/{repository}` as `immutable_tags_settings{enabled, rules[]}` [1]. Rules are Go RE2 regexes [7].
  - `POST .../immutabletags/verify` returns the tags that match a regex [1]. It is read-only in effect, but it is a `POST`, and the required scope is **UNVERIFIED**.
  - The error code returned when deleting an immutable tag or digest is **UNVERIFIED**.
  - tidekeeper should evaluate the rules locally and exclude matches before planning.
- **Idempotency:** a manifest that is already gone returns `404` [4]. Tag-delete idempotency is **UNVERIFIED**.

## 5. Rate limits and errors

- **Hub API** [1]:
  - The limit is per minute. Every request returns `X-RateLimit-Limit`, `X-RateLimit-Remaining` and `X-RateLimit-Reset` (unix timestamp).
  - On exceeding the limit the response is `429` with `Retry-After` (seconds).
  - The numeric limit is not published (**UNVERIFIED**).
- **Abuse rate limit** [10]:
  - Applies to all Hub properties, per IPv4 address or IPv6 /64, and is "in the order of thousands of requests per minute".
  - It returns a plain `429`. The pull-limit `429` has a longer message that includes a link.
- **Pull rate limits** [9], [10]:
  - Personal (authenticated): 200 per 6 h. Unauthenticated: 100 per 6 h per IP. Pro, Team and Business: unlimited.
  - Headers: `ratelimit-limit`, `ratelimit-remaining`, `docker-ratelimit-source`.
  - Pull limits are not relevant to deletion, but they matter if tidekeeper issues manifest `GET`s, so it should use `HEAD`.
- **Registry DELETE status codes:** `202`, `401`, `403`, `404`, `405`, `429` and `500` (async retry) [4].
- **Hub auth:** `401` on failed `/v2/auth/token` [2].

## 6. Native lifecycle / retention policies

- **No native retention or lifecycle policy engine is documented** in the consulted pages [6], [7], [8], [10]. The absence is **UNVERIFIED** (absence of evidence only).
- **Related signals:**
  - `tag_status` = `inactive` means no push or pull in the past month [1].
  - The UI "Stale" marker means not pulled in over 6 months [8].
  - The Image Management UI supports bulk delete [8].
- **Coexistence:** the only concurrent actors are humans in the UI and other API clients.
  - **Immutable tags** act as a provider-side lock. tidekeeper should treat them as protected, never as errors to retry.

## 7. Delete permission verification (D13)

- **Hub API:** `GET /v2/namespaces/{ns}/repositories/{repo}` returns the caller's `permissions{read, write, admin}` [1].
  - There is no `delete` flag. Whether `admin` implies tag or image delete is **UNVERIFIED**.
  - Required permission: repository read, which is `scope-repository-read` for OATs [11].
- **Registry token server** [5]:
  - The client requests `scope=repository:<ns>/<repo>:delete`.
  - The server "will take the intersection of the requested and granted actions" and does not treat partial grants as an error.
  - The documented example token is a JWT with an `access` claim listing `actions` [5].
  - Decoding that claim would be a side-effect-free check. However, the same page calls the token "opaque" [5], and Docker does not document Hub's claim format, so this is **UNVERIFIED** for production Hub.
  - Needs only the credential itself.
- **Token scope introspection:**
  - `GET /v2/access-tokens` and `GET /v2/access-tokens/{uuid}` return PAT `scopes` [1]. Whether a bearer derived from that same PAT may call them is **UNVERIFIED**.
  - `GET /v2/orgs/{org}/access-tokens/{id}` (OAT) requires token-management rights [1], [10], so it is not suitable.
- **Verdict:** partial. Recommended plan check:
  1. Decode the registry token `access[].actions` (best effort).
  2. Fall back to the documented config-declared capability.
  3. Never probe with a real DELETE.

## 8. Authentication

| tidekeeper type | Mechanism | Status | Minimum permissions | Source |
|---|---|---|---|---|
| `static-token` (OAT) | OAT secret exchanged at `POST /v2/auth/token` with `identifier` = org name. For the registry, Basic auth with org name and OAT at `auth.docker.io/token`; OAT works with `docker login` and the org name, so this is inferred and **UNVERIFIED** for the raw token endpoint. | **Preferred** for org namespaces. Requires Team or Business. Limits: 10 (Team) or 100 (Business) tokens per org, up to 50 repositories per token, optional expiry up to 1 year. | **Plan:** `scope-repository-list` (org) + `scope-repository-read` + `scope-tag-read`. **Apply:** add `scope-tag-admin` (delete tags) + `scope-image-delete` (registry deletes, includes push and pull). | [1], [10], [11] |
| `static-token` (PAT) | Username + PAT at `POST /v2/auth/token`. For the registry, Basic auth with username and PAT [4]. | Supported. Required for personal namespaces. | One permission for all repositories the account can access, with no per-repository restriction [11]. **Plan:** "Repo Read-only" (`repo:read`). **Apply:** "Repo Read, Write, Delete" [11]. The API scope string for that level is presumably `repo:admin` (valid scopes: `repo:admin`, `repo:write`, `repo:read`, `repo:public_read`) [1]; the mapping is **UNVERIFIED**. | [1], [2], [11] |
| `basic` (password) | Username + password. | **Discouraged** (blocked unless explicit exception). "least secure", has no scopes, and is unavailable when SSO is enforced. | n/a | [1], [2] |
| `oidc` | Docker "OIDC connections". | **Not usable** for tidekeeper today. GitHub Actions only (GHEC and GHES not supported), org accounts only, Team or Business required. The exchange is performed by `docker/login-action` ≥ 4.5.0, and no public exchange endpoint is documented (**UNVERIFIED**). There is **no Kubernetes ServiceAccount / workload identity** federation. | n/a | [13], [14] |

- **SSO enforcement:** password auth is "not available if your organization has SSO enforced". Use a PAT or OAT [1], [2].
- **Kubernetes ServiceAccount annotations/labels:** none. Docker Hub has no workload identity integration (inferred from [13], [14]).

## 9. Soft delete and recovery

- **No native soft delete or restore** is documented; the UI action is "Delete forever" [8].
- **Recovery from tidekeeper's record** (original manifest JSON + tags):
  1. `PUT /v2/{name}/manifests/{tag}` with the original bytes and media type [4].
  2. This only succeeds if every referenced blob still exists. Otherwise the blobs must be re-pushed through the documented upload flow [4].
  3. Whether Hub keeps blobs after a manifest delete, and for how long, is **UNVERIFIED**.
  4. Re-pushing needs push scope (`scope-image-push` or PAT Read & Write) [11].
  5. Immutable-tag rules may block re-creating a tag name only if it still exists [7].
- **Recommendation:** treat Docker Hub deletes as irreversible unless the recovery record includes, or links to, a copy of the blobs.

## 10. Open questions

1. **Tag DELETE route on the Hub API:** the exact path, the status codes, and whether it untags only or also removes the manifest. Confirm with a Docker-published OpenAPI update or official docs. The OAT reference says it exists [11].
2. **Deleting a tagged manifest by digest:** does it return `403`, or does it delete and untag? [4] contradicts itself. Confirm via docs clarification or a controlled test on a throwaway repository.
3. **Top-level tag digest:** is an index digest returned on tag objects? Confirm from the spec, or from a read-only call on a public repository.
4. **Effect of HEAD on `last_pulled`:** does `HEAD /manifests` update `tag_last_pulled` or `images[].last_pulled`? Confirm from Docker docs.
5. **Registry token claim format:** whether `access[].actions` in the Hub registry JWT is stable or contractual (D13).
6. **Rate limits and paging:** the Hub API per-minute limit value and the maximum `page_size`.
7. **Child manifests:** children handling when an index is deleted through the Registry API, and the fate of referrers, signatures and attestations.
8. **Storage reclaim:** timing and blob retention after deletion. This affects recovery.
9. **Immutable-tag errors:** the error code for delete attempts on immutable tags, and the scope needed for `immutabletags/verify`.
10. **OATs on the registry:** confirmation that an OAT works with Basic auth at `auth.docker.io/token`.
11. **PAT scope mapping:** `repo:admin` ↔ "Repo Read, Write, Delete".
12. **Retention feature:** whether any Hub-side inactivity retention feature exists. None was found in the docs.

## Sources

1. Docker Hub API reference (2-beta) and OpenAPI spec — <https://docs.docker.com/reference/api/hub/latest/> and <https://docs.docker.com/reference/api/hub/latest.yaml> — consulted 2026-12-17
2. Docker Hub API — Create access token (`POST /v2/auth/token`) and deprecated `POST /v2/users/login` — <https://docs.docker.com/reference/api/hub/latest/operations/AuthCreateAccessToken/> , <https://docs.docker.com/reference/api/hub/latest/operations/PostUsersLogin/> — consulted 2026-12-17
3. Docker Hub API — `tag` / `image` / `paginated_tags` schemas — <https://docs.docker.com/reference/api/hub/latest/schemas/tag/> , <https://docs.docker.com/reference/api/hub/latest/schemas/image/> — consulted 2026-12-17
4. Supported registry API for Docker Hub (Registry HTTP API V2 subset, incl. "Deleting Images") and OpenAPI — <https://docs.docker.com/reference/api/registry/latest/> and <https://docs.docker.com/reference/api/registry/latest.yaml> — consulted 2026-12-17
5. Registry authentication — <https://docs.docker.com/reference/api/registry/auth/> — consulted 2026-12-17
6. Tags on Docker Hub — <https://docs.docker.com/docker-hub/repos/manage/hub-images/tags/> — consulted 2026-12-17
7. Immutable tags on Docker Hub — <https://docs.docker.com/docker-hub/repos/manage/hub-images/immutable-tags/> — consulted 2026-12-17
8. Image Management — <https://docs.docker.com/docker-hub/repos/manage/hub-images/manage/> — consulted 2026-12-17
9. Docker Hub pull usage and limits — <https://docs.docker.com/docker-hub/usage/pulls/> — consulted 2026-12-17
10. Docker Hub usage and limits (abuse rate limit) — <https://docs.docker.com/docker-hub/usage/> ; Create and manage organization access tokens — <https://docs.docker.com/security/access-tokens/organization-access-tokens/> (reached via <https://docs.docker.com/enterprise/security/access-tokens/>) — consulted 2026-12-17
11. Access token reference (PAT permissions, OAT scopes, Hub API support) — <https://docs.docker.com/security/access-tokens/reference/> ; Access tokens overview — <https://docs.docker.com/security/access-tokens/> — consulted 2026-12-17
12. Docker Hub API changelog and deprecated endpoints — <https://docs.docker.com/reference/api/hub/changelog/> , <https://docs.docker.com/reference/api/hub/deprecated/> — consulted 2026-12-17
13. OIDC connections overview — <https://docs.docker.com/security/authentication/oidc-connections/> — consulted 2026-12-17
14. Create and manage OIDC connections — <https://docs.docker.com/security/authentication/oidc-connections/create-manage/> — consulted 2026-12-17

<!-- Reference definitions for the numbered citations above. -->

[1]: <https://docs.docker.com/reference/api/hub/latest/>
[2]: <https://docs.docker.com/reference/api/hub/latest/operations/AuthCreateAccessToken/>
[3]: <https://docs.docker.com/reference/api/hub/latest/schemas/tag/>
[4]: <https://docs.docker.com/reference/api/registry/latest/>
[5]: <https://docs.docker.com/reference/api/registry/auth/>
[6]: <https://docs.docker.com/docker-hub/repos/manage/hub-images/tags/>
[7]: <https://docs.docker.com/docker-hub/repos/manage/hub-images/immutable-tags/>
[8]: <https://docs.docker.com/docker-hub/repos/manage/hub-images/manage/>
[9]: <https://docs.docker.com/docker-hub/usage/pulls/>
[10]: <https://docs.docker.com/docker-hub/usage/>
[11]: <https://docs.docker.com/security/access-tokens/reference/>
[12]: <https://docs.docker.com/reference/api/hub/changelog/>
[13]: <https://docs.docker.com/security/authentication/oidc-connections/>
[14]: <https://docs.docker.com/security/authentication/oidc-connections/create-manage/>
