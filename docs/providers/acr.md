# Azure Container Registry (ACR)

> Research status: partial. Consulted: 2026-12-17. Adapter implemented in F5 (2026-12-22) and
> tested against fixtures shaped after the OpenAPI specification; **no real registry contacted
> yet** (see [Implementation](#11-implementation-f5)).
> Every factual statement links to official documentation. Statements that could not be
> confirmed from an official source are marked **UNVERIFIED** and must not drive
> implementation until confirmed.

All sources were consulted on 2026-12-17. Numbers in brackets refer to the Sources list.

## Summary

| Topic | Answer | Source |
|---|---|---|
| Recommended client approach | `azidentity` for Entra tokens + `azcontainerregistry` (beta, v0.2.3) for the ACR token exchange and the `/acr/v1` + `/v2` data-plane calls. The fallback is `azidentity` plus `net/http` against the same documented REST API. | [1] [16] [17] [18] |
| Delete granularity | Delete manifest by digest (`DELETE /v2/{repo}/manifests/{digest}`); a manifest can **only** be deleted by digest. Untag supported: `DELETE /acr/v1/{repo}/_tags/{tag}` removes only the tag. | [1] [3] |
| Space reclaimed | Billing stops immediately after deletion. Storage is recovered by an asynchronous process. Untagging frees no space. | [3] |
| Last pull date exposed | **No.** The manifest attributes are `createdTime`, `lastUpdateTime`, `imageSize`, `tags`, `architecture`, `os`, `references`, `configMediaType`, `changeableAttributes`; there is no pull timestamp. | [1] |
| Delete permission verifiable without side effects (D13) | **Partial.** (a) ARM `Permissions - List For Resource` returns the caller's `actions`/`dataActions` on the registry; (b) ask `/oauth2/token` for a `delete` scope and read the JWT `access` claim. ACR's behaviour for (b) is **UNVERIFIED**. | [20] [2] [21] |
| Native soft delete / restore | Yes, **preview**: 1–90 days (default 7). Not compatible with the untagged-manifest retention policy, geo-replication or artifact cache. | [4] |
| Preferred auth type | `workload-identity` (Microsoft Entra Workload ID on AKS); `managed-identity` when not on AKS. | [13] [12] |

## 1. Go SDK and no-SDK alternative

- **`github.com/Azure/azure-sdk-for-go/sdk/azidentity`**: v1.15.0, GA. It provides
  `NewWorkloadIdentityCredential`, `NewManagedIdentityCredential`, `NewClientSecretCredential`,
  `NewClientCertificateCredential` and `NewDefaultAzureCredential` [18].
- **`github.com/Azure/azure-sdk-for-go/sdk/containers/azcontainerregistry`**: latest published
  v0.2.3 (2025-04-15); 0.2.4 is "Unreleased" in the CHANGELOG [16] [17]. It is pre-1.0 (beta). The
  SDK README says to use "stable, non-beta modules" if you need production readiness [19].
  - `Client`: `NewListRepositoriesPager`, `NewListManifestsPager`, `NewListTagsPager`,
    `GetManifestProperties`, `GetManifest`, `DeleteManifest`, `DeleteTag`,
    `UpdateManifestProperties`, `DeleteRepository` [16].
  - `AuthenticationClient` (added in 0.2.2): `ExchangeAADAccessTokenForACRRefreshToken` and
    `ExchangeACRRefreshTokenForACRAccessToken` [16] [17].
  - Since 0.2.3 the default Entra audience for all clouds is
    `https://containerregistry.azure.net` [17].
- **Measured by the project on 2026-12-17** (linux/amd64, static, `-s -w`):
  - `azidentity` + Distribution API over `net/http`: 8.5 MB, 12 modules.
  - `azidentity` + `azcontainerregistry` v0.2.3: 8.6 MB, 13 modules.
- **No-SDK alternative:** everything needed is a documented REST API [1]:
  - `/acr/v1/_catalog`, `/acr/v1/{name}/_manifests`, `/acr/v1/{name}/_manifests/{digest}`,
    `/acr/v1/{name}/_tags[/{reference}]`, `/v2/{name}/manifests/{reference}`.
  - `POST /oauth2/exchange` (Entra access token → ACR refresh token).
  - `POST /oauth2/token` (ACR refresh token + scope → ACR access token).

  The cost is two form-POSTs plus scope handling and token caching. Request signing is not needed
  (bearer tokens) [2].
- **Recommendation:** `azidentity` + `azcontainerregistry`.
  - Rationale: the project rule says token exchange must use the official library, and the only
    official Go implementation of the ACR exchange is in `azcontainerregistry`. It costs +1 module
    and +0.1 MB compared with `net/http`.
  - Pin the exact version and wrap it behind tidekeeper's provider interface, so it can be
    replaced by the `net/http` fallback if the beta API breaks.

## 2. Naming and structure

- **Registry name:** global scope, 5–50 alphanumerics [15].
- **Login server:** `<registry-name>.azurecr.io`. The spec describes the login server as "likely
  to be similar to `{registry-name}.azurecr.io`" [1]. Exact casing and sovereign-cloud suffixes
  are **UNVERIFIED**.
- **Repository** names may contain namespaces with `/` (spec: "Name of the image (including the
  namespace)") [1]. ACR-specific length and character rules are **UNVERIFIED**; until confirmed,
  validate against the OCI Distribution name grammar.
- **Proposed tidekeeper declaration** (fictitious values):

  ```yaml
  provider: acr
  registry: myregistry.azurecr.io      # ^[a-zA-Z0-9]{5,50}\.azurecr\.io$ (public cloud only)
  repositories:
    - team-a/api                       # explicit, or a pattern resolved through _catalog
  ```

- **Catalog listing permissions:**
  - Scope-map tokens cannot list the catalog [11].
  - In ABAC mode, catalog listing needs the separate role **Container Registry Repository Catalog
    Lister** [8].
  - `validate` should therefore accept explicit repository lists for both cases.

## 3. Listing

- **Repositories:** `GET /acr/v1/_catalog?n=&last=`, returning `{"repositories": [...]}` and a
  `Link` header for the next page [1] [2].
- **Manifests:** `GET /acr/v1/{name}/_manifests?n=&last=&orderby=` [1].
  - `orderby` values: `none`, `timedesc`, `timeasc`. Ordering is by **LastUpdatedOn**.
  - Each entry includes `digest`, `imageSize`, `createdTime`, `lastUpdateTime`, `architecture`,
    `os`, `references`, `configMediaType`, `tags`, `changeableAttributes`.
  - The `changeableAttributes` are `deleteEnabled`, `writeEnabled`, `listEnabled`, `readEnabled`.
  - The response carries `link` / `Link` "next paginated result".
- **Tags:** `GET /acr/v1/{name}/_tags?n=&last=&orderby=&digest=`. A tag carries `name`, `digest`,
  `createdTime`, `lastUpdateTime`, `signed` and `changeableAttributes` [1].
- **Pagination:** cursor-based with `n` + `last` ("values lexically after last"). The `Link`
  header is omitted on the last page [2]. Maximum `n` is **UNVERIFIED**.
- **Untagged manifests:** they are listed. Once untagged, the `tags` array is absent from the
  metadata [3]. Manifests with `listEnabled=false` may be hidden from listings [7].
- **Dates:** `createdTime` and `lastUpdateTime` exist per manifest and per tag. There is **no last
  pull date** [1]. Age rules must use `createdTime` / `lastUpdateTime` (or the image config
  `created`).
- **Sizes and indexes:**
  - `imageSize` is per manifest [1]. Whether it includes layers or counts shared layers, and its
    value for an index/manifest list, is **UNVERIFIED**.
  - `references` lists the children of a manifest list [1].

## 4. Deletion

- **Delete by digest:** `DELETE /v2/{name}/manifests/{digest}` returns 202 or 404 [1].
  - It deletes the manifest, **all its tags**, and layers unique to it. Shared layers are kept [3].
- **Delete by tag (CLI semantics):** `az acr repository delete --image repo:tag` deletes the
  manifest and **all other tags** pointing to it [3]. At the REST level a manifest can only be
  deleted by digest [1].
- **Untag:** `DELETE /acr/v1/{name}/_tags/{reference}` returns 202 or 404 [1].
  - Only the tag reference is removed; no space is freed [3].
  - **Warning:** if the untagged-manifest **retention policy** is enabled, untagging schedules the
    manifest for deletion after N days (0–365, where 0 means immediate) [5]. Treat "untag" as
    "delayed delete" on such registries.
- **Indexes:**
  - Whether deleting a manifest list also deletes its child manifests is **UNVERIFIED**.
  - The soft-delete doc states that restoring a manifest list "doesn't recursively restore any
    underlying soft-deleted manifests" [4].
- **Referrers:** ACR supports OCI v1.1 referrers and documents deleting a referrer graph with
  `oras manifest delete` [22]. Whether deleting a subject automatically deletes its referrers is
  **UNVERIFIED**.
- **Space:** billing stops immediately. Storage is reclaimed asynchronously, so reported usage
  updates later [3].
- **Locks:**
  - Attributes `writeEnabled=false` or `deleteEnabled=false` on a tag or manifest **block deletion**
    [7].
  - Tag and manifest attributes are independent; locking a tag does not lock its manifest [7].
  - Repository-level attributes also exist [1] [7].
  - `acr purge` skips locked items unless `--include-locked` is passed [6].
  - The exact HTTP status and error code returned for a locked delete are **UNVERIFIED**.
  - tidekeeper should read `changeableAttributes` and skip locked items in `plan`.
- **Idempotency:** both delete endpoints document `404` when the object does not exist [1]. Map it
  to `noop-404`.

## 5. Rate limits and errors

Limits are in requests per minute (r/m), per SKU [14]:

| Category | Scope | Basic/Standard | Premium |
|---|---|---|---|
| DataplaneRead (GET/HEAD/OPTIONS) | registry / identity | 10,000 / 5,000 | 20,000 / 10,000 |
| MetadataRead (`GetListRepositories`, `GetListTags`, `GetListManifests`, `GetManifestProperties`, …) | registry / identity | 4,000 / 2,000 | 8,000 / 4,000 |
| DataplaneDelete | registry / identity | 1,000 / 500 | 4,000 / 2,000 |
| OAuth (exchange + token) | registry | 10,000 | 20,000 |

- MetadataRead also counts toward DataplaneRead.
- The limits are "best-effort approximate maximums", not an SLA.
- Exceeding a limit returns **HTTP 429** with a **`Retry-After`** header [14].
- Error bodies use `AcrErrors` (`errors[].code/message/detail`) [1]. A 401 carries a
  `Www-Authenticate: Bearer realm=…,service=…,scope=…` challenge [2].

## 6. Native lifecycle / retention policies

| Feature | Status | Behaviour | Coexistence risk |
|---|---|---|---|
| Retention policy for untagged manifests | Preview, Premium only | Deletes untagged manifests N days (0–365) after untag. Only Docker media types are covered (OCI manifests and indexes are ignored). Applies only to manifests untagged after the policy was enabled. Skips `deleteEnabled=false`. | tidekeeper untag ⇒ delayed hard delete. `plan` must warn. [5] |
| Soft delete policy | Preview, all SKUs | See §9 | Mutually exclusive with the retention policy [4] |
| `acr purge` (ACR Task) | Preview | Filter by regex and `--ago`, `--keep`, `--untagged`, `--dry-run`. Default deletes tags only. | Double management. Recommend disabling purge tasks on repositories that tidekeeper manages. [6] |

tidekeeper preflight should read the registry's retention and soft-delete policy (control plane)
and report it. The required read permission is part of the "Configuration Reader" role [8].
Reading it through ARM from tidekeeper is optional and **UNVERIFIED** in API detail.

## 7. Delete permission verification (D13)

Result: **partial** (warn, unless strict mode).

1. **ARM `Permissions - List For Resource`** [20]:
   - Call: `GET https://management.azure.com/subscriptions/{sub}/resourcegroups/{rg}/providers/Microsoft.ContainerRegistry/registries/{name}/providers/Microsoft.Authorization/permissions?api-version=2022-04-01`.
   - It "Gets all permissions the caller has for a resource" and returns `actions`, `notActions`,
     `dataActions` and `notDataActions`. It has no side effects.
   - In RBAC mode, check `Microsoft.ContainerRegistry/registries/artifacts/delete` (AcrDelete) [9].
   - In ABAC mode, check the dataAction
     `Microsoft.ContainerRegistry/registries/repositories/content/delete` (Repository Contributor)
     [9].
   - Limitations:
     - It needs the ARM resource ID and an ARM-audience token.
     - Wildcards (`*`) must be matched.
     - ABAC **conditions** (per-repository scoping) are not in the documented response schema, so
       a repository-scoped grant cannot be confirmed for a specific repository (**UNVERIFIED**).
     - Deny assignments are not reflected (**UNVERIFIED**).
     - Whether the call itself needs any role is **UNVERIFIED**.
2. **Registry token introspection:**
   - Request `POST /oauth2/token` with `scope=repository:<repo>:delete` and decode the JWT `access`
     claim [2].
   - The Distribution token spec says the token server returns the **intersection** of the
     requested and granted actions, without an error [21].
   - ACR tokens carry an `access[].actions` claim [2]. ACR's conformance to the intersection rule,
     and the exact action name ACR uses for delete, are **UNVERIFIED**.
   - It is side-effect free (only a token issuance, counted under the OAuth rate limit [14]). It
     works for Entra identities and scope-map tokens alike.

Recommendation: implement (2) as the primary check when confirmed by a test against a real
registry. Use (1) as a supplementary check when the ARM resource ID is configured. Otherwise
report "not verifiable".

## 8. Authentication

The Entra flow: obtain an Entra token (audience `https://containerregistry.azure.net` [17]), then
`POST /oauth2/exchange` → ACR refresh token, then `POST /oauth2/token` with a scope → ACR access
token [2].

| tidekeeper `authType` | Mechanism | Status | Notes |
|---|---|---|---|
| `workload-identity` | Microsoft Entra Workload ID (federated credential on an app registration or user-assigned identity) via `azidentity.WorkloadIdentityCredential` | **Preferred** | ServiceAccount annotation `azure.workload.identity/client-id: <client-id>` (optional `azure.workload.identity/tenant-id`). Pod **label** `azure.workload.identity/use: "true"` is required. The webhook injects `AZURE_FEDERATED_TOKEN_FILE`; do not hard-code the path [13]. |
| `managed-identity` | System- or user-assigned managed identity (`ManagedIdentityCredential`) | Supported | "Can only be used from select Azure services that support managed identities" [12]. |
| `oidc` / client secret | Service principal + secret (`ClientSecretCredential`) | Supported (discouraged for in-cluster use) | The SP password default expiry is 1 year [12]. |
| `client-cert` | Service principal + certificate (`ClientCertificateCredential`) | Supported | [18] |
| `static-token` | ACR non-Entra token + scope map | Supported (exception) | Actions: `content/read`, `content/write`, `content/delete`, `metadata/read`, `metadata/write`. No catalog listing. Cannot be assigned to Entra identities. Which action authorises **untag** is **UNVERIFIED**. [11] |
| `basic` (admin user) | Registry admin user | **Discouraged / blocked** | "High level of access. Single account per registry". No RBAC [12]. |

**Minimum roles.** The registry's role assignment permissions mode decides which roles apply [8]
[10]. Legacy `AcrPull`/`AcrDelete` are **not honoured** in ABAC mode [10].

| Mode | Plan (read-only) | Apply (list + delete + untag) |
|---|---|---|
| RBAC Registry Permissions | `AcrPull` (`Microsoft.ContainerRegistry/registries/pull/read`) [9] | `AcrPull` + `AcrDelete` (`Microsoft.ContainerRegistry/registries/artifacts/delete`, "delete artifacts and tags across all repositories") [8] [9] |
| RBAC Registry + ABAC Repository Permissions | `Container Registry Repository Reader` (`repositories/metadata/read`, `repositories/content/read`), plus `Container Registry Repository Catalog Lister` (`registries/catalog/read`) if repositories are discovered [9] | `Container Registry Repository Contributor` (adds `metadata/write`, `content/write`, `metadata/delete`, `content/delete`) [9], optionally scoped by ABAC condition [10] |

- The ABAC mode has no delete-only built-in role, so Contributor also grants write.
- A custom role with only read + delete dataActions is possible in principle. Whether it can carry
  ABAC repository conditions is **UNVERIFIED**.

## 9. Soft delete and recovery

- **Soft delete policy (preview)** [4]:
  - Retention is 1–90 days (default 7). Autopurge runs every 24 h.
  - It covers deleted artifacts **and untagged tags**.
  - It is available on all SKUs. Soft-deleted artifacts are billed as storage.
  - It is not supported with geo-replication or artifact cache. It cannot be enabled together with
    the retention policy. Manual purge is not supported.
- **Restore:** `az acr manifest restore -r <reg> -n repo:tag [-d digest] [-f]` [4].
  - A restore applies one tag at a time.
  - Restoring a manifest list does not restore its children.
  - Restoring a subject does not restore referrers; the subject must be restored first.
  - Pushing a manifest with the same digest as a soft-deleted one is **not allowed**; it must be
    restored instead.
  - Required permissions: `Microsoft.ContainerRegistry/registries/deleted/read` and
    `.../deleted/restore/action`.
  - A REST/Go API for restore is not in the stable data-plane spec [1] (**UNVERIFIED** whether a
    preview API exists).
- **Recovery from tidekeeper's recovery record:**
  - With soft delete enabled, recovery is through the restore command above.
  - Without soft delete, the original manifest JSON can be re-`PUT` to
    `/v2/{name}/manifests/{reference}` [1], **only if all referenced blobs still exist**. Unique
    layers are reclaimed asynchronously after deletion [3]; otherwise the image must be rebuilt and
    pushed.
  - With soft delete enabled, re-pushing the same digest is blocked [4].

## 10. Open questions

| Item | How to confirm |
|---|---|
| Does `/oauth2/token` return only granted actions (intersection) for `repository:<repo>:delete`, and what delete action name does ACR use? | Test against a sandbox registry with an AcrPull-only identity; decode the JWT. |
| HTTP status and error code when deleting a locked (`deleteEnabled=false`) tag or manifest | Sandbox test, or ACR error code docs. |
| Does deleting a manifest list cascade to children? Does deleting a subject cascade to referrers? | Sandbox test, or ACR OCI referrers docs. |
| Meaning of `imageSize` for indexes and shared layers | Microsoft docs or support. |
| Maximum `n` for `_catalog` / `_manifests` / `_tags` | Sandbox test. |
| How ARM permission listing reflects ABAC conditions and deny assignments | Azure RBAC docs on `Microsoft.Authorization/permissions`. |
| Scope-map action required for untag | Sandbox test with a token lacking `content/delete`. |
| Soft delete restore REST API (for automation) | Azure REST reference, when GA. |
| Repository naming limits; login server for sovereign clouds | ACR naming docs. |

## 11. Implementation (F5)

Verified 2026-12-22 against the stable 2021-07-01 OpenAPI specification [1] and the
azcontainerregistry v0.2.3 / azidentity v1.15.0 sources:

- **Authentication.** Entra authTypes: azidentity credential → `GetToken` with scope
  `https://containerregistry.azure.net/.default` → `AuthenticationClient.ExchangeAADAccessTokenForACRRefreshToken`
  (`POST /oauth2/exchange`, `grant_type=access_token`). oras-go then performs the standard
  OAuth2 refresh grant at the challenge realm (`POST /oauth2/token`) for each scope. The refresh
  token is cached and renewed 5 minutes before its JWT `exp` (30 minutes assumed when unreadable).
  Native authTypes: scope-map token (`static-token`: token name + password) and admin user
  (`basic`) through the distribution token flow (`GET /oauth2/token` with basic credentials).
- **Listing.** `GET /acr/v1/_catalog`, `/acr/v1/{name}/_manifests` and `/acr/v1/{name}/_tags`
  with `n`, `api-version=2021-07-01` and `Link` pagination restricted to the same origin.
  Untagged manifests and index children are listed (unlike generic OCI). The listing has no
  manifest media type: an entry with `references` is treated as an index; `configMediaType`
  other than an image config becomes the artifact type (Helm charts, OCI artifacts).
- **Locks.** A manifest is `Immutable` (decision `protected`) when its own
  `deleteEnabled`/`writeEnabled` is false **or any of its tags is locked**: whether ACR refuses to
  delete a manifest whose tag is locked is unverified, so tidekeeper assumes it does.
- **Sizes.** Images use `imageSize`; indexes use the sum of their children (upper bound),
  because `imageSize` for indexes is unverified.
- **Deletion.** By digest through `DELETE /v2/{name}/manifests/{digest}`; untag through
  `DELETE /acr/v1/{name}/_tags/{reference}`; 404 `MANIFEST_UNKNOWN` is a no-op.
- **Signatures.** Manifests reachable only through cosign tags (`sha256-<hex>.sig|.att|.sbom`)
  are marked as artifacts and stay out of scope by default.
- **Service principal certificates** must be RSA (azidentity rejects other key types).

Still open (needs a sandbox registry, with the owner's permission): items in §10, the exact
behaviour of `/oauth2/token` with oras-go's extra `client_id` form field, and `n` limits.

## Sources

1. Azure REST API specs: ACR data-plane OpenAPI, stable 2021-07-01 — <https://github.com/Azure/azure-rest-api-specs/blob/main/specification/containerregistry/data-plane/Registry/stable/2021-07-01/containerregistry.json> (consulted 2026-12-17)
2. Azure/acr: "Azure Container Registry integration with Azure Active Directory" (AAD-OAuth.md) — <https://github.com/Azure/acr/blob/main/docs/AAD-OAuth.md> (consulted 2026-12-17)
3. Delete container images in ACR — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-delete> (consulted 2026-12-17)
4. Soft delete policy (preview) — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-soft-delete-policy> (consulted 2026-12-17)
5. Retention policy for untagged manifests — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-retention-policy> (consulted 2026-12-17)
6. Automatically purge images (`acr purge`) — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-auto-purge> (consulted 2026-12-17)
7. Lock a container image — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-image-lock> (consulted 2026-12-17)
8. ACR built-in roles overview — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-rbac-built-in-roles-overview> (consulted 2026-12-17)
9. Azure built-in roles for Containers (role definitions) — <https://learn.microsoft.com/en-us/azure/role-based-access-control/built-in-roles/containers> (consulted 2026-12-17)
10. Azure ABAC repository permissions in ACR — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-rbac-abac-repository-permissions> (consulted 2026-12-17)
11. Non-Microsoft Entra token-based repository permissions — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-token-based-repository-permissions> (consulted 2026-12-17)
12. Authenticate with ACR (options) — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-authentication> (consulted 2026-12-17)
13. AKS Microsoft Entra Workload ID overview — <https://learn.microsoft.com/en-us/azure/aks/workload-identity-overview> (consulted 2026-12-17)
14. ACR service tiers and limits (API request rate limits) — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-skus> (consulted 2026-12-17)
15. Naming rules for Azure resources (Microsoft.ContainerRegistry) — <https://learn.microsoft.com/en-us/azure/azure-resource-manager/management/resource-name-rules> (consulted 2026-12-17)
16. pkg.go.dev: azcontainerregistry — <https://pkg.go.dev/github.com/Azure/azure-sdk-for-go/sdk/containers/azcontainerregistry> (consulted 2026-12-17)
17. azcontainerregistry CHANGELOG — <https://github.com/Azure/azure-sdk-for-go/blob/main/sdk/containers/azcontainerregistry/CHANGELOG.md> (consulted 2026-12-17)
18. pkg.go.dev: azidentity — <https://pkg.go.dev/github.com/Azure/azure-sdk-for-go/sdk/azidentity> (consulted 2026-12-17)
19. Azure SDK for Go README (beta modules note) — <https://github.com/Azure/azure-sdk-for-go/blob/main/README.md> (consulted 2026-12-17)
20. Azure REST: Permissions - List For Resource (2022-04-01) — <https://learn.microsoft.com/en-us/rest/api/authorization/permissions/list-for-resource?view=rest-authorization-2022-04-01> (consulted 2026-12-17)
21. CNCF Distribution: token authentication specification — <https://distribution.github.io/distribution/spec/auth/token/> and JWT spec <https://distribution.github.io/distribution/spec/auth/jwt/> (consulted 2026-12-17)
22. Manage OCI artifacts and supply chain artifacts with ORAS in ACR — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-manage-artifact> (consulted 2026-12-17)

<!-- Reference definitions for the numbered citations above. -->

[1]: <https://github.com/Azure/azure-rest-api-specs/blob/main/specification/containerregistry/data-plane/Registry/stable/2021-07-01/containerregistry.json>
[2]: <https://github.com/Azure/acr/blob/main/docs/AAD-OAuth.md>
[3]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-delete>
[4]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-soft-delete-policy>
[5]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-retention-policy>
[6]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-auto-purge>
[7]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-image-lock>
[8]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-rbac-built-in-roles-overview>
[9]: <https://learn.microsoft.com/en-us/azure/role-based-access-control/built-in-roles/containers>
[10]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-rbac-abac-repository-permissions>
[11]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-token-based-repository-permissions>
[12]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-authentication>
[13]: <https://learn.microsoft.com/en-us/azure/aks/workload-identity-overview>
[14]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-skus>
[15]: <https://learn.microsoft.com/en-us/azure/azure-resource-manager/management/resource-name-rules>
[16]: <https://pkg.go.dev/github.com/Azure/azure-sdk-for-go/sdk/containers/azcontainerregistry>
[17]: <https://github.com/Azure/azure-sdk-for-go/blob/main/sdk/containers/azcontainerregistry/CHANGELOG.md>
[18]: <https://pkg.go.dev/github.com/Azure/azure-sdk-for-go/sdk/azidentity>
[19]: <https://github.com/Azure/azure-sdk-for-go/blob/main/README.md>
[20]: <https://learn.microsoft.com/en-us/rest/api/authorization/permissions/list-for-resource?view=rest-authorization-2022-04-01>
[21]: <https://distribution.github.io/distribution/spec/auth/token/>
[22]: <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-manage-artifact>
