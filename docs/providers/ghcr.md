# GitHub Container Registry (ghcr.io)

> Research status: complete (with the open questions in §10). Consulted: 2026-12-17.
> Every factual statement links to official documentation. Statements that could not be
> confirmed from an official source are marked **UNVERIFIED** and must not drive
> implementation until confirmed.

Numbers in brackets, such as [1], point to the [Sources](#sources) list. All sources were
consulted on 2026-12-17.

## Summary

| Topic | Answer | Source |
|---|---|---|
| Recommended client approach | GitHub REST API (Packages endpoints) over `net/http`. No official Go SDK exists. The `ghcr.io` OCI endpoint is used only to read manifests for recovery records | [1], [12] |
| Delete granularity | By package version (one version = one manifest digest, **UNVERIFIED** wording). **No documented untag** | [1] |
| Space reclaimed | Not documented → **UNVERIFIED** | — |
| Last pull date exposed | **No.** Version fields: `created_at`, `updated_at`, `deleted_at`, `metadata.container.tags`. No download count or size either | [1] |
| Delete permission verifiable without side effects (D13) | **Partial.** Token scopes are visible via the `X-OAuth-Scopes` header (classic PAT). The package `admin` role is not exposed by any documented API → result "not verifiable" (warn) | [7], [4] |
| Native soft delete / restore | **Yes.** Restore a package or version within **30 days**, if the namespace has not been reused | [1], [3] |
| Preferred auth type | `static-token`: classic PAT with `read:packages` + `delete:packages`. `GITHUB_TOKEN` is also supported inside Actions (deletion is in public preview). No short-lived credential from Kubernetes is documented | [1], [2], [3] |

## 1. Go SDK and no-SDK alternative

- **No official Go SDK.** GitHub's official libraries are octokit.js, octokit.rb and
  octokit.net. `google/go-github` is listed as a third-party library "not maintained by
  GitHub" [12].
- **No-SDK approach:** the needed endpoints are a handful of JSON calls on
  `https://api.github.com` [1]:
  - list packages;
  - list versions;
  - get version;
  - delete version;
  - restore version.

  Headers: `Authorization: Bearer <token>`, `Accept: application/vnd.github+json` and
  `X-GitHub-Api-Version: 2026-03-10` [1].
- **No request signing and no token exchange.** Only a static bearer token, so there are no
  security-sensitive flows to hand-write.
- **Recommendation:** `net/http` only (zero extra modules). Use the OCI Distribution API on
  `ghcr.io` only to fetch manifest JSON for recovery records. The registry token flow for
  `ghcr.io` is not documented beyond `docker login` with a PAT [2] → **UNVERIFIED**; reuse the
  shared OCI client.

## 2. Naming and structure

- **Image:** `ghcr.io/NAMESPACE/IMAGE_NAME[:TAG|@sha256:...]`, where `NAMESPACE` is "the
  name of the personal account or organization to which the image is scoped" [2]. Image
  names may contain extra path segments; the docs show `ghcr.io/NAMESPACE/IMAGE_NAME/release:1.14.1`
  [2].
- **REST mapping:** `package_type=container` and `package_name` = image path under the
  namespace [1].
  - Org-owned: `/orgs/{org}/packages/container/{package_name}/...`.
  - User-owned: `/users/{username}/packages/...`, or `/user/packages/...` for the
    authenticated user [1].
  - Org names are case-insensitive [1].
- **Encoding:** path parameters "must be URL encoded ... any slashes ... replaced with `%2F`"
  [11]. This matters for nested image names.
- **Owner type:** GHCR has granular, user/org-scoped permissions. A package may be linked to a
  repository, but its namespace is the owner, not the repository [4], [2].
- **Proposed config:**

  ```yaml
  registry: ghcr.io
  owner: example-org
  ownerType: org          # org | user
  packages: ["app", "tools/cli"]   # or a pattern
  ```

  - Validate `ghcr.io/(?P<owner>[A-Za-z0-9-]+)(/(?P<pkg>[a-z0-9._/-]+))?`.
  - The exact GitHub login and package name character rules are **UNVERIFIED**; validate
    loosely and let `validate` resolve them with a read-only `GET` package call.

## 3. Listing

- **Packages:** `GET /orgs/{org}/packages?package_type=container`, with optional
  `visibility=public|private|internal`. Each package has `version_count` and `visibility`
  [1].
- **Versions:** `GET /orgs/{org}/packages/container/{package_name}/versions`, with
  `state=active|deleted` (default `active`) [1]. Each version has these fields [1]:
  - `id`
  - `name`
  - `url`
  - `html_url`
  - `created_at`
  - `updated_at`
  - `deleted_at`
  - `metadata.package_type`
  - `metadata.container.tags[]`
- **Digest:** that `name` holds the manifest digest (`sha256:...`) is **UNVERIFIED**. The
  schema only says `name: string`.
- **Not exposed:** sizes, download or pull counts, last pull date, and media type [1].
  - `notPulledSinceDays` and size-based rules must be rejected by `validate` for GHCR.
  - Media type and size must come from the OCI manifest on `ghcr.io`, if needed.
- **Untagged versions:** versions with an empty `tags` array. Explicit documentation is
  **UNVERIFIED**.
- **Multi-arch indexes:** whether the index and each platform manifest appear as separate
  versions (children untagged) is **UNVERIFIED**. This is critical: deleting an "untagged"
  child of a kept index would break it. tidekeeper's `untagged` rule must resolve index
  children through the OCI API before deleting.
- **Pagination:** `page` / `per_page` (default 30, maximum 100) [1], with a `link` header
  (`rel="next"`) [10].

## 4. Deletion

- **Delete version:**
  - Org-owned: `DELETE /orgs/{org}/packages/container/{package_name}/versions/{package_version_id}`.
  - User-owned: `DELETE /user/packages/...` or `DELETE /users/{username}/packages/...`.
  - Returns 204; other statuses are 401, 403 and 404 [1].
  - Token scopes: `read:packages` + `delete:packages` [1].
- **Who may delete:**
  - The deleting guide requires admin access to the package [3].
  - The org endpoint text additionally says "The authenticated user must have admin
    permissions in the organization", plus admin on the package for granular registries [1].
  - These two statements are inconsistent → see §10.
- **5,000-download restriction:** "If the package is public and the package version has more
  than 5,000 downloads, you cannot delete the package version." [1], [3]
  - Download counts are not exposed, so `plan` cannot predict this.
  - The error status is **UNVERIFIED**.
  - Report it as `failed` with the API message.
- **Delete by tag:** no endpoint. Resolve tag → version from `metadata.container.tags`, then
  delete the version. This removes all tags of that version.
- **Untag:** **not documented**. There is no REST endpoint to remove a single tag; GraphQL
  does not apply to granular-permission registries [3]. Per D8, duplicate rules are skipped
  and `untagSurplusTags` is unsupported on GHCR.
- **OCI Distribution `DELETE /v2/.../manifests/<ref>` on `ghcr.io`:** not documented →
  **UNVERIFIED**. Do not use.
- **Index children and referrers:** semantics when an index or signature version is deleted
  are **UNVERIFIED**.
- **Space reclaim:** timing of blob GC is not documented → **UNVERIFIED**. Deleted versions
  stay restorable for 30 days [3].
- **Immutable tags or locks:** none documented → **UNVERIFIED** (none expected).
- **Idempotency:** deleting an already-deleted version presumably returns 404 (listed
  status), but this is **UNVERIFIED**.

## 5. Rate limits and errors

- **Primary rate limits** [6]:
  - Authenticated users (PAT): 5,000 requests per hour.
  - `GITHUB_TOKEN`: 1,000 requests per hour per repository (15,000 on GitHub Enterprise
    Cloud resources).
  - GitHub App installations: 5,000 requests per hour or more.
- **Secondary rate limits** [6]:
  - At most 100 concurrent requests.
  - At most 900 points per minute per REST endpoint. `GET` costs 1 point; `DELETE` costs 5
    points, so about 180 deletes per minute per endpoint.
  - Content-creation limits (80 per minute, 500 per hour) apply to content-generating
    requests.
  - Limits "subject to change without notice", and there is no way to query secondary limit
    status [6].
- **Headers:**
  - `x-ratelimit-limit`
  - `x-ratelimit-remaining`
  - `x-ratelimit-used`
  - `x-ratelimit-reset` (epoch seconds)
  - `x-ratelimit-resource` [6]
- **On 403 or 429:**
  - If `retry-after` is present, wait that many seconds.
  - Else, if `x-ratelimit-remaining` is 0, wait until `x-ratelimit-reset`.
  - Else, wait at least one minute and then back off exponentially [6].
  - "Continuing to make requests while you are rate limited may result in the banning of
    your integration." [6]
- **Recommendation:** serialize deletes, with a default of about 1 delete per second.

## 6. Native lifecycle / retention policies

- **No GHCR retention or cleanup policy feature** was found in the consulted docs [1]–[4].
  Confirming its absence would need a broader docs search → **UNVERIFIED**.
- **Common alternative:** user-written Actions workflows calling the same REST API. There is
  no double-management risk from a native feature, but warn users about overlapping
  workflows.

## 7. Delete permission verification (D13)

- **Scopes (classic PAT):** every REST response carries `X-OAuth-Scopes`. Check that it
  contains `delete:packages` and `read:packages` [7].
  - The check is side-effect free; for example, use the response of the read-only package
    `GET` already made by `plan`.
  - Whether `X-OAuth-Scopes` is present for `GITHUB_TOKEN` is **UNVERIFIED**.
- **Package admin role:**
  - Required: [3], [4].
  - No documented read-only API returns the caller's role on a package. The package and
    version schemas have no `permissions` field [1].
- **Mapping:**
  - Scope missing → **fail**.
  - Scopes present → **warn "delete permission not verified"**, because the role is unknown.
  - Strict mode (`requireVerifiedDeletePermission`) → fail.
  - During `apply`, the first 403 stops deletions for the registry (D13).

## 8. Authentication

| tidekeeper type | How | Status | Source |
|---|---|---|---|
| `static-token` (classic PAT) | `Authorization: Bearer`. Scopes: `read:packages` for `plan`; `read:packages` + `delete:packages` for `apply`; `write:packages` additionally for restore. `repo` is **not** needed for GHCR because it supports granular permissions. If the organization requires SSO, enable SSO on the token. The user must have the package `admin` role (granted automatically to the publisher; org owners get it too) | **Preferred** outside Actions (only documented option) | [1], [2], [4], [5] |
| `static-token` (`GITHUB_TOKEN` in Actions) | Workflow `permissions: packages: read\|write\|none` (no separate delete level). Deleting or restoring needs the repository to hold `admin` on the package; this is automatic if the workflow published it, otherwise grant it via "Manage Actions access". Deletion via `GITHUB_TOKEN` is **public preview**. The level needed for delete (`write`) is **UNVERIFIED** | Supported (preview) | [3], [8], [9] |
| Fine-grained PAT | Docs list "Using fine-grained personal access token to access Packages" as a limitation | **Not supported** | [5] |
| GitHub App installation token | The App permission list contains no Packages permission. Packages docs say only classic PATs (and `GITHUB_TOKEN`) are supported | **Not supported** | [13], [2] |
| `oidc` / short-lived from Kubernetes | Not documented for GitHub Packages | **Not available** → **UNVERIFIED** absence | — |

- The PAT should come from a Kubernetes Secret or a file. It is long-lived, so recommend an
  expiration date.
- tidekeeper should warn when `X-OAuth-Scopes` contains scopes beyond `read:packages`,
  `delete:packages` and `write:packages`, for example `repo` [2].

## 9. Soft delete and recovery

- **Native restore:**
  - Org: `POST /orgs/{org}/packages/container/{package_name}/versions/{package_version_id}/restore`.
  - User: equivalent `/user/...` and `/users/{username}/...` endpoints.
  - Token scopes: `read:packages` + `write:packages` [1].
  - Conditions [3]:
    - deleted within the last 30 days;
    - "The same package namespace and version is still available and not reused".
  - Find deleted versions with `state=deleted` on the versions list (`deleted_at` field) [1].
  - Whether tags come back on restore is **UNVERIFIED**.
- **Recovery record for GHCR:** store at least these fields:
  - `owner`
  - `ownerType`
  - `package_name`
  - `package_version_id`
  - digest
  - tags
  - original manifest JSON
- **Recovery paths:**
  - Within 30 days, use the restore endpoint.
  - After 30 days, re-push the manifest and blobs from the original source. GHCR has no
    documented way to re-attach a single tag except a manifest `PUT` by tag via the OCI API
    (**UNVERIFIED**).

## 10. Open questions

1. **Version `name`:** whether it is always the manifest digest for `container` packages.
   Confirm with a read-only `GET` on a public test package.
2. **Multi-arch indexes:** whether platform manifests are separate (untagged) versions, and
   what deleting an index does to them.
3. **Org delete authorization:** org-admin vs package-admin (the REST endpoint text and the
   deleting guide differ).
4. **Status code** when the 5,000-download rule blocks a delete.
5. **`GITHUB_TOKEN`:** the required `packages:` level for delete, and whether
   `X-OAuth-Scopes` is returned.
6. **OCI `DELETE` on `ghcr.io`:** whether it is supported (manifest or tag).
7. **Blob GC timing** after version deletion.
8. **Native retention:** confirm that no GHCR retention feature exists.
9. **Restore and tags:** whether restored versions recover their tags.
10. **Name rules:** GitHub login and container package name character rules.

## Sources

All consulted 2026-12-17.

1. <https://docs.github.com/en/rest/packages/packages>
2. <https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry>
3. <https://docs.github.com/en/packages/learn-github-packages/deleting-and-restoring-a-package>
4. <https://docs.github.com/en/packages/learn-github-packages/about-permissions-for-github-packages>
5. <https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens>
6. <https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api>
7. <https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps>
8. <https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax>
9. <https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility>
10. <https://docs.github.com/en/rest/using-the-rest-api/using-pagination-in-the-rest-api>
11. <https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api>
12. <https://docs.github.com/en/rest/using-the-rest-api/libraries-for-the-rest-api>
13. <https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps> (and <https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens:> no Packages entries)

<!-- Reference definitions for the numbered citations above. -->

[1]: <https://docs.github.com/en/rest/packages/packages>
[2]: <https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry>
[3]: <https://docs.github.com/en/packages/learn-github-packages/deleting-and-restoring-a-package>
[4]: <https://docs.github.com/en/packages/learn-github-packages/about-permissions-for-github-packages>
[5]: <https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens>
[6]: <https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api>
[7]: <https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps>
[8]: <https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax>
[9]: <https://docs.github.com/en/packages/learn-github-packages/configuring-a-packages-access-control-and-visibility>
[10]: <https://docs.github.com/en/rest/using-the-rest-api/using-pagination-in-the-rest-api>
[11]: <https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api>
[12]: <https://docs.github.com/en/rest/using-the-rest-api/libraries-for-the-rest-api>
[13]: <https://docs.github.com/en/rest/authentication/permissions-required-for-github-apps>
