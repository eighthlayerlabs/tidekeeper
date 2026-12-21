# Google Artifact Registry (Docker format, including `gcr.io` repositories)

> Research status: complete (with the open questions in §10). Consulted: 2026-12-17.
> Every factual statement links to official documentation. Statements that could not be
> confirmed from an official source are marked **UNVERIFIED** and must not drive
> implementation until confirmed.

Numbers in brackets, such as [3], point to the [Sources](#sources) list. All sources were
consulted on 2026-12-17.

## Summary

| Topic | Answer | Source |
|---|---|---|
| Recommended client approach | `golang.org/x/oauth2/google` for identity (ADC, metadata server, WIF credential configs) plus Artifact Registry REST API v1 over `net/http`. Do not use the gRPC SDK. Project baseline: 6.6 MB / 2 modules, compared with 16.2 MB / 33 modules for the SDK | [29], [30], [6]–[18] |
| Delete granularity | By digest: `packages.versions.delete`, or `batchDelete`. Untag: `packages.tags.delete`, which removes only the tag. Deleting a tagged version needs `force=true`, which also deletes its tags | [10], [11], [13], [4] |
| Space reclaimed | Not immediate. "Unreferenced layers are deleted daily." | [4] |
| Last pull date exposed | **No.** The REST resources have no pull or download time field. Data Access audit logs (`Docker-GetManifest`) are the only documented trace of pulls, and they must be enabled | [6], [8], [32] |
| Delete permission verifiable without side effects (D13) | **Yes.** `repositories.testIamPermissions` for `artifactregistry.versions.delete` (plus `artifactregistry.tags.delete` for untag). Per-version fallback: `versions.batchDelete` with `validateOnly=true` | [17], [11] |
| Native soft delete / restore | **No.** "Once you delete an image, you cannot undo the action." | [4] |
| Preferred auth type | `workload-identity` (Workload Identity Federation for GKE, or WIF credential config on other Kubernetes or clouds) through ADC. Also supported: metadata server on GCE. A service account JSON key (`key-file`) is discouraged | [25], [26], [27], [29] |

## 1. Go SDK and no-SDK alternative

- **Official SDK:** `cloud.google.com/go/artifactregistry`, latest v1.29.0, published
  2026-12-16 [30]. The `apiv1` package provides `NewClient` (gRPC) and `NewRESTClient`, and
  exposes `ListDockerImages`, `DeleteVersion`, `BatchDeleteVersions` and
  `TestIamPermissions` [30]. Project measurement on 2026-12-17 (linux/amd64, static,
  `-s -w`): **16.2 MB, 33 modules** (gRPC, OpenTelemetry, protobuf).
- **No-SDK alternative:** all the operations tidekeeper needs are plain JSON REST calls on
  `https://artifactregistry.googleapis.com/v1/...` [6]–[18]. They need only an OAuth2 bearer
  token with scope `https://www.googleapis.com/auth/cloud-platform` (read-only calls also
  accept `cloud-platform.read-only`) [7], [10]. Project measurement: **6.6 MB, 2 modules**
  with `golang.org/x/oauth2/google` plus `net/http`.
- **Cost of the REST approach:**
  - hand-written structs for about 6 resources;
  - polling long-running operations, because `versions.delete` returns an `Operation`
    resolved via `operations.get` [10], [18];
  - Google error JSON parsing.

  Token acquisition stays in the official library.
- **Recommendation:** use `golang.org/x/oauth2/google` (latest v0.38.0, published
  2026-11-06 [29]) with `FindDefaultCredentials` and `CredentialsFromJSONWithType`, plus REST
  over `net/http`.
  - The library implements every identity flow: ADC, metadata server, `external_account` (WIF)
    and impersonation [29].
  - Do **not** use the deprecated `CredentialsFromJSON`. It does not validate the credential
    type, which is a documented security risk [29].
  - The Docker endpoint (OCI Distribution API) is optional. tidekeeper can use it to fetch
    manifests for recovery records (§9), using the same bearer token.

## 2. Naming and structure

- **Docker repository:** `LOCATION-docker.pkg.dev/PROJECT-ID/REPOSITORY` [3].
- **Image:** `LOCATION-docker.pkg.dev/PROJECT-ID/REPOSITORY/IMAGE[:TAG|@sha256:...]` [3].
- **Domain-scoped projects:** for legacy projects such as `example.com:my-project`, the colon
  becomes a slash: `LOCATION-docker.pkg.dev/example.com/my-project/REPOSITORY/IMAGE` [3].
- **`LOCATION`:** a region (e.g. `europe-west1`) or a multi-region (`asia`, `europe`, `us`)
  [33].
- **Project ID rules:** 6–30 characters; lowercase letters, digits and hyphens; must start
  with a letter; cannot end with a hyphen [34].
- **Repository name rules:** must be unique per location within a project [35]. The
  character rules for repository names were not found → **UNVERIFIED**.
- **REST resource names:**
  - Repository: `projects/PROJECT/locations/LOCATION/repositories/REPOSITORY`.
  - Image path (package): `.../packages/PACKAGE`.
  - Digest (version): `.../packages/PACKAGE/versions/sha256:...`.
  - Tag: `.../packages/PACKAGE/tags/TAG`.

  "If the package or version ID parts contain slashes, the slashes are escaped" [8], [12]. The
  exact escaping (`%2F`) is **UNVERIFIED** and should be confirmed by a read-only list call.
- **`gcr.io` hostnames:** all `gcr.io` URLs are hosted on Artifact Registry as `gcr.io`
  repositories (GA) [1]:

  | `gcr.io` hostname | AR location | AR repository name |
  |---|---|---|
  | `gcr.io` | `us` | `gcr.io` |
  | `asia.gcr.io` | `asia` | `asia.gcr.io` |
  | `eu.gcr.io` | `europe` | `eu.gcr.io` |
  | `us.gcr.io` | `us` | `us.gcr.io` |

  `HOST/PROJECT/IMAGE` therefore maps to REST parent
  `projects/PROJECT/locations/<loc>/repositories/<host>` with package `IMAGE`. This mapping
  is inferred from [1]; confirm it with a read-only list call → **UNVERIFIED** in detail.
- **Container Registry status:** "Container Registry is shut down as of March 18, 2025.
  Writing images to Container Registry is unavailable." `gcr.io` URLs hosted on Artifact
  Registry are not affected [2]. Container Registry does not support identity federation
  [28].

**Proposed config validation (tidekeeper):**

- **pkg.dev registries:** accept `^(?P<loc>[a-z0-9-]+)-docker\.pkg\.dev/(?P<project>[a-z][a-z0-9-]{4,28}[a-z0-9])/(?P<repo>[^/]+)$`.
  - Example: `europe-west1-docker.pkg.dev/my-project/my-repo`.
  - Legacy domain-scoped projects need an extra `DOMAIN/` segment before the project.
  - Tighten `repo` once its rules are verified.
- **gcr.io registries:** accept `^(gcr\.io|us\.gcr\.io|eu\.gcr\.io|asia\.gcr\.io)/(?P<project>…)$`.
  - Example: `eu.gcr.io/my-project` resolves to location `europe`, repository `eu.gcr.io`.
  - `validate` resolves the repository with `repositories.get` (read-only).

## 3. Listing

- **Images with metadata:** `GET v1/{parent=projects/*/locations/*/repositories/*}/dockerImages`.
  - Permission: `artifactregistry.dockerImages.list`. The roles page spells it
    `artifactregistry.dockerimages.list` [7], [24].
  - Paging: `pageSize` (maximum 1,000), `pageToken` / `nextPageToken`, and `orderBy` [7].
  - Each `DockerImage` has the following fields [6]:
    - `name` (`.../dockerImages/IMAGE@sha256:...`)
    - `uri`
    - `tags[]`
    - `imageSizeBytes` ("calculated size of the image")
    - `uploadTime`
    - `buildTime`
    - `updateTime`
    - `mediaType`
    - `artifactType`
    - `imageManifests[]`: for multi-arch indexes; lists child `digest`, `architecture` and
      `os`.
- **Versions:** `GET .../packages/*/versions`.
  - Paging and filters: `pageSize` (maximum 1,000), `pageToken`, `view`, `orderBy`, and a
    `filter` on `name` / `annotations` [9].
  - A `Version` has `createTime`, `updateTime`, `relatedTags[]` ("up to 100 tags") and
    `metadata`. `metadata` carries `imageSizeBytes`, `mediaType` and `buildTime` for Docker
    [8].
- **Packages:** `GET .../repositories/*/packages` [15].
- **Tags:** `GET .../packages/*/tags`, with filters on `name` and `version`; `pageSize`
  maximum 1,000 [14].
- **No last pull date.** None of `DockerImage`, `Version` or `Tag` has a pull or download
  field [6], [8], [12].
  - Pulls appear only as `Docker-GetManifest` Data Access audit log entries (`DATA_READ`)
    [32]. Data Access logs must be enabled explicitly [32].
  - `notPulledSinceDays` must therefore be rejected by `validate` for GAR, unless a future
    audit-log-based source is added.
- **Untagged manifests:** they are listed as docker images with empty `tags` [6]. This is
  **UNVERIFIED** by an explicit statement. `gcrane` is recommended for "listing untagged
  images" [5].
- **Children of indexes:** whether they appear as separate `dockerImages` entries is
  **UNVERIFIED**. Cleanup policies "don't delete images referenced by a parent manifest" [20],
  which implies the children are separate versions.
- **Repository size:** `sizeBytes` on the repository resource [16].
- **Docker Registry API limits:** format-specific (Docker) list calls are capped at 10,000
  results. The REST API is not capped [21]. Avoid `/v2/_catalog`, which can return 429 even
  within quota [5], [21].
- **Migrated `gcr.io` images:** these upload times can be the copy date, not the original
  upload date, unless the images were copied with the automatic migration tool [19]. A
  2024-03-15 known issue reported upload time set to zero (1970) for migrated images [31].
  tidekeeper should treat `uploadTime` ≤ 1970-01-02 as "unknown" (fail-safe: keep).

## 4. Deletion

- **Delete by digest:**
  - Call: `DELETE v1/{name=.../packages/*/versions/*}`.
  - Permission: `artifactregistry.versions.delete`.
  - Returns an `Operation` that "will complete once the version has been deleted" [10].
  - `force`: "By default, a version that is tagged may not be deleted. If force=true, the
    version and any tags pointing to the version are deleted." [10]
- **Batch delete:** `versions.batchDelete` takes `names[]` and `validateOnly`. The maximum
  batch size is service-determined [11].
- **Untag (supported):**
  - Call: `DELETE v1/{name=.../packages/*/tags/*}`.
  - Permission: `artifactregistry.tags.delete`.
  - Returns an empty JSON body [13].
  - Equivalent CLI: `gcloud artifacts docker tags delete` [4].
- **OCI Distribution DELETE:** Artifact Registry implements OCI Distribution Spec 1.1 [5]. The
  audit log reference lists `Docker-DeleteManifest` ("Delete an image manifest file") and
  `Docker-DeleteTag`, both requiring `artifactregistry.repositories.deleteArtifacts` [32].
  So the Docker endpoint accepts manifest and tag deletes, but the HTTP semantics (status
  codes, tagged-manifest behaviour) are not documented → **UNVERIFIED**. Prefer the REST API.
- **Index deletion:** whether deleting an index version deletes its child manifests is
  **UNVERIFIED**. Cleanup policies delete children "when the cleanup policy is next run" after
  the parent is deleted [20]. That statement is about cleanup policies only.
- **Referrers and attachments:** attachments "are deleted when the image they are attached to
  is deleted" [19].
- **Space reclaim:** "Deleting images doesn't immediately delete the referenced layers.
  Unreferenced layers are deleted daily." [4]
- **Immutable tags:**
  - Repository setting `dockerConfig.immutableTags` [16]. When it is enabled, these
    operations are blocked [3]:
    - "Delete a tagged image. Deleting untagged images is still permitted."
    - "Remove a tag from an image."
  - Readable with `repositories.get`, so `plan` can detect it.
  - The error code returned when it blocks a delete is **UNVERIFIED** (likely
    `FAILED_PRECONDITION`/400; confirm).
- **Idempotency:** the status for an already-deleted version or tag (expected 404
  `NOT_FOUND`) is **UNVERIFIED**.

## 5. Rate limits and errors

- **Per-project quotas, per region or multi-region [21]:**
  - 60,000 requests per minute;
  - 18,000 write requests per minute;
  - 18,000 delete requests per minute.
- **Per-user quotas:** unlimited by default, and can be capped [21].
- **Cleanup-policy deletions:** these count toward the delete quota [21].
- **Usage limits:**
  - The quotas page gives 300,000 cleanup-policy deletions per repository per day [21].
  - The cleanup overview says "600,000 deletions per repository, per day" [19].
  - These two figures conflict; record both.
- **HTTP 429:** returned when project quotas are exceeded, or on repeated `/v2/_catalog`
  calls [22]. A `Retry-After` header is not documented → **UNVERIFIED**. Use exponential
  backoff.
- **Repository create/delete:** limited to 30 per region per minute (not used by tidekeeper)
  [21].

## 6. Native lifecycle / retention policies

- **Cleanup policies** [19], [20]:
  - **Types:** delete and keep policies (conditional keep, or keep most recent versions).
  - **Limit:** maximum 10 per repository.
  - **Conditions:** `tagState` (`TAGGED`/`UNTAGGED`/`ANY`), `tagPrefixes`,
    `versionNamePrefixes`, `packageNamePrefixes`, `olderThan`, `newerThan` [16].
  - **Precedence:** keep wins over delete; among delete policies, the shortest retention
    wins.
  - **Schedule:** applied by a periodic background job; changes take effect within about one
    day.
  - **Dry run:** `cleanupPolicyDryRun`, a repository field [16].
- **No Kubernetes awareness.** Cleanup policies can delete in-use images.
- **Coexistence risk:** a GAR delete policy can remove images that tidekeeper would keep (for
  example, in-use digests). Recommendations:
  - `plan` reads `repositories.get` and **warns** when `cleanupPolicies` contains a delete
    policy and `cleanupPolicyDryRun` is false.
  - Document that users should either disable native delete policies or set dry run on
    repositories managed by tidekeeper.
  - Immutable tags interact with both tools (see §4).

## 7. Delete permission verification (D13)

- **Verifiable: yes.**
  - Call: `POST v1/{resource=projects/*/locations/*/repositories/*}:testIamPermissions` with
    body
    `{"permissions":["artifactregistry.versions.delete","artifactregistry.tags.delete"]}`.
  - Response: "a subset ... that the caller is allowed" [17].
  - Scope: `cloud-platform` or `cloud-platform.read-only` [17].
  - No specific IAM permission is listed for the call itself [17].
- **Mapping:**
  - Granted `versions.delete` → ok.
  - Missing → fail.
  - Missing `tags.delete` only → untag-based rules are skipped or fail.
- **Fallback, per version, with no side effects:** `versions.batchDelete` with
  `validateOnly=true`: "the request is performed without deleting data" (AIP-163) [11]. Whether
  validation includes the IAM check is **UNVERIFIED**.
- **Caveats (UNVERIFIED):**
  - `testIamPermissions` reflects allow policies. Whether IAM deny policies and conditional
    bindings are reflected is not documented on the method page.
  - It does not account for immutable tags. Read `dockerConfig.immutableTags` separately
    (§4).

## 8. Authentication

| tidekeeper type | How | Status | Source |
|---|---|---|---|
| `workload-identity` (GKE) | Workload Identity Federation for GKE. Grant roles directly to the principal `principal://iam.googleapis.com/projects/PROJECT_NUMBER/locations/global/workloadIdentityPools/PROJECT_ID.svc.id.goog/subject/ns/NAMESPACE/sa/KSA_NAME`, or impersonate an IAM service account: grant `roles/iam.workloadIdentityUser` and annotate the KSA `iam.gke.io/gcp-service-account=SA@PROJECT.iam.gserviceaccount.com`. Tokens come from the GKE metadata server via ADC | **Preferred** | [26], [29] |
| `workload-identity` (non-GKE Kubernetes or other clouds) | Workload Identity Federation with a credential configuration file (`gcloud iam workload-identity-pools create-cred-config ... --credential-source-file=/var/run/service-account/token`) mounted from a ConfigMap and referenced by `GOOGLE_APPLICATION_CREDENTIALS`. It "doesn't contain a private key". Go support exists since `golang.org/x/oauth2` v0.0.0-20210218202405-ba52d332ba99, type `external_account` | **Preferred** | [27], [29] |
| `managed-identity` (GCE metadata) | ADC falls back to the metadata server on GCE | Supported | [29] |
| `key-file` | Service account JSON key (`service_account`), loaded with `CredentialsFromJSONWithType(..., google.ServiceAccount, ...)`. Google: keys "are a security risk", so "choose a more secure alternative" | **Discouraged** (blocked unless explicit exception) | [25], [29] |
| `static-token` | Short-lived OAuth access token (user `oauth2accesstoken`). Lifetime "60 minutes", so only for ad-hoc use | Supported, not for long runs | [25] |

Artifact Registry is GA for identity federation with "No known limitations" [28].

**Minimum roles, granted on the repository [4], [23], [24]:**

- **`plan` (read-only):** `roles/artifactregistry.reader`. It includes:
  - `dockerimages.list`;
  - `versions.list` / `versions.get`;
  - `tags.list`;
  - `packages.list`;
  - `repositories.get`.
- **`apply` (list + delete + untag):** `roles/artifactregistry.repoAdmin`. This is the
  smallest predefined role with `versions.delete`, `tags.delete` and
  `repositories.deleteArtifacts`. `writer` has none of them [24].
- **`gcr.io` repositories:** `repoAdmin` works too. `createOnPushRepoAdmin` adds repository
  creation, which tidekeeper does not need [23].
- **Least-privilege custom role:**
  - `artifactregistry.repositories.get`
  - `artifactregistry.dockerimages.list`
  - `artifactregistry.versions.list`
  - `artifactregistry.versions.get`
  - `artifactregistry.versions.delete`
  - `artifactregistry.tags.list`
  - `artifactregistry.tags.delete`
  - `artifactregistry.packages.list`
  - Plus `artifactregistry.repositories.downloadArtifacts` if manifests are fetched through
    the Docker endpoint [24], [32].

## 9. Soft delete and recovery

- **No native soft delete or restore.** "Once you delete an image, you cannot undo the action."
  [4] (No soft-delete feature was found in the release notes [31].)
- **Recovery from a tidekeeper record:** re-push the original manifest JSON with the same
  media type (`PUT /v2/.../manifests/<digest>`). This needs
  `artifactregistry.repositories.uploadArtifacts` (`writer`) [24]. Then re-create the tags
  (`tags.create` or a manifest PUT by tag).
  - This only works while the referenced layer blobs still exist, because unreferenced layers
    are deleted daily [4].
  - After GC, the layers must be pushed again from the original source.
  - Recovery must therefore happen quickly, or the record must reference a layer source.
  - **UNVERIFIED** in practice.

## 10. Open questions

1. **Docker endpoint `DELETE /v2/<name>/manifests/<digest>`:** status codes, and behaviour
   with tags or immutable tags. Confirm with a sandbox repository.
2. **Escaping of slashes in package IDs** (`%2F`?) in REST names. Confirm with a read-only
   `packages.list`.
3. **Index children:** whether deleting an index version deletes or orphans the child
   manifests, and whether children are listed as separate `dockerImages`.
4. **Error codes:** for an immutable-tag violation and for an already-deleted version or tag.
   Confirm in a sandbox.
5. **`testIamPermissions`:** whether it honours IAM deny policies and conditions. Check the
   IAM docs.
6. **`batchDelete validateOnly`:** whether it performs the IAM permission check.
7. **Cleanup-policy deletion limit:** 300,000 vs 600,000 per repository per day (the two
   official pages disagree).
8. **Repository name character rules.**
9. **`Retry-After` on 429:** whether it is present.

## Sources

All consulted 2026-12-17.

1. <https://docs.cloud.google.com/artifact-registry/docs/transition/gcr-repositories>
2. <https://docs.cloud.google.com/artifact-registry/docs/transition/transition-from-gcr>
3. <https://docs.cloud.google.com/artifact-registry/docs/docker/names>
4. <https://docs.cloud.google.com/artifact-registry/docs/docker/manage-images>
5. <https://docs.cloud.google.com/artifact-registry/docs/reference/docker-api>
6. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.dockerImages>
7. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.dockerImages/list>
8. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.versions>
9. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.versions/list>
10. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.versions/delete>
11. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.versions/batchDelete>
12. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.tags>
13. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.tags/delete>
14. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.tags/list>
15. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages/list>
16. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories>
17. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories/testIamPermissions>
18. <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.operations/get>
19. <https://docs.cloud.google.com/artifact-registry/docs/repositories/cleanup-policy-overview>
20. <https://docs.cloud.google.com/artifact-registry/docs/repositories/cleanup-policy>
21. <https://docs.cloud.google.com/artifact-registry/quotas>
22. <https://docs.cloud.google.com/artifact-registry/docs/docker/troubleshoot>
23. <https://docs.cloud.google.com/artifact-registry/docs/access-control>
24. <https://docs.cloud.google.com/iam/docs/roles-permissions/artifactregistry>
25. <https://docs.cloud.google.com/artifact-registry/docs/docker/authentication>
26. <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/workload-identity>
27. <https://docs.cloud.google.com/iam/docs/workload-identity-federation-with-kubernetes>
28. <https://docs.cloud.google.com/iam/docs/federated-identity-supported-services>
29. <https://pkg.go.dev/golang.org/x/oauth2/google> (v0.38.0)
30. <https://pkg.go.dev/cloud.google.com/go/artifactregistry> and <https://pkg.go.dev/cloud.google.com/go/artifactregistry/apiv1> (v1.29.0)
31. <https://docs.cloud.google.com/artifact-registry/docs/release-notes>
32. <https://docs.cloud.google.com/artifact-registry/docs/audit-logging>
33. <https://docs.cloud.google.com/artifact-registry/docs/repositories/repo-locations>
34. <https://docs.cloud.google.com/resource-manager/docs/creating-managing-projects>
35. <https://docs.cloud.google.com/artifact-registry/docs/repositories/create-repos>

<!-- Reference definitions for the numbered citations above. -->

[1]: <https://docs.cloud.google.com/artifact-registry/docs/transition/gcr-repositories>
[2]: <https://docs.cloud.google.com/artifact-registry/docs/transition/transition-from-gcr>
[3]: <https://docs.cloud.google.com/artifact-registry/docs/docker/names>
[4]: <https://docs.cloud.google.com/artifact-registry/docs/docker/manage-images>
[5]: <https://docs.cloud.google.com/artifact-registry/docs/reference/docker-api>
[6]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.dockerImages>
[7]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.dockerImages/list>
[8]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.versions>
[9]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.versions/list>
[10]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.versions/delete>
[11]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.versions/batchDelete>
[12]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.tags>
[13]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.tags/delete>
[14]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages.tags/list>
[15]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories.packages/list>
[16]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories>
[17]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.repositories/testIamPermissions>
[18]: <https://docs.cloud.google.com/artifact-registry/docs/reference/rest/v1/projects.locations.operations/get>
[19]: <https://docs.cloud.google.com/artifact-registry/docs/repositories/cleanup-policy-overview>
[20]: <https://docs.cloud.google.com/artifact-registry/docs/repositories/cleanup-policy>
[21]: <https://docs.cloud.google.com/artifact-registry/quotas>
[22]: <https://docs.cloud.google.com/artifact-registry/docs/docker/troubleshoot>
[23]: <https://docs.cloud.google.com/artifact-registry/docs/access-control>
[24]: <https://docs.cloud.google.com/iam/docs/roles-permissions/artifactregistry>
[25]: <https://docs.cloud.google.com/artifact-registry/docs/docker/authentication>
[26]: <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/workload-identity>
[27]: <https://docs.cloud.google.com/iam/docs/workload-identity-federation-with-kubernetes>
[28]: <https://docs.cloud.google.com/iam/docs/federated-identity-supported-services>
[29]: <https://pkg.go.dev/golang.org/x/oauth2/google>
[30]: <https://pkg.go.dev/cloud.google.com/go/artifactregistry>
[31]: <https://docs.cloud.google.com/artifact-registry/docs/release-notes>
[32]: <https://docs.cloud.google.com/artifact-registry/docs/audit-logging>
[33]: <https://docs.cloud.google.com/artifact-registry/docs/repositories/repo-locations>
[34]: <https://docs.cloud.google.com/resource-manager/docs/creating-managing-projects>
[35]: <https://docs.cloud.google.com/artifact-registry/docs/repositories/create-repos>
