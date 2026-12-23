# Harbor (self-hosted) and OVHcloud Managed Private Registry

> Research status: partial. Behaviour comes from official docs or Harbor source code; §11 lists what was measured against a live Harbor v2.16.0 (2026-12-23), which overrides any **UNVERIFIED** mark below. Consulted: 2026-12-17.
> Every factual statement links to official documentation. Statements that could not be
> confirmed from an official source are marked **UNVERIFIED** and must not drive
> implementation until confirmed.

One adapter, `tidekeeper-harbor`, covers two providers: `provider: harbor` (self-hosted) and `provider: ovh` (OVHcloud
Managed Private Registry, "MPR"). MPR is "based on open-source solutions such as Docker and the CNCF Harbor project"
and is managed "via the Harbor interface or Docker registry API" [24]. OVH calls it "a managed, authenticated Harbor
instance" [25]. The API reference used here is the Harbor v2.16.0 swagger [1] (v2.16.0 was released 2026-11-10 [2]).
MPR exposes Harbor **2.15.1** [26], so check any 2.16-only behaviour against 2.15 first (see §10).

Notation: `[n]` = entry *n* in [Sources](#sources), all consulted 2026-12-17. "Source code" citations point to the
`v2.16.0` tag of `goharbor/harbor`. They describe what the code does, not a documented contract.

## Summary

| Topic | Answer | Source |
|---|---|---|
| Recommended client approach | Harbor REST API `/api/v2.0` over stdlib `net/http` with HTTP basic auth (robot account). No SDK, no token exchange. Do not call the OVH API. | [1] |
| Delete granularity | Delete artifact by digest or tag (removes the manifest and **all** its tags). **Untag supported** through the Harbor API (`DELETE …/tags/{tag}`). Untag through OCI `DELETE /v2/<name>/manifests/<tag>` is **not** supported (400 `UNSUPPORTED`). | [1][3][4][15] |
| Space reclaimed | Only after Harbor garbage collection (GC) runs. GC needs a system-level permission. | [7][8] |
| Last pull date exposed | Yes: `pull_time` on both the artifact and the tag. It is written asynchronously (10 s default flush), can be disabled instance-wide, and is skewed by scanners unless an admin enables a setting. | [1][11][21][22] |
| Delete permission verifiable without side effects (D13) | Yes: `GET /api/v2.0/users/current/permissions?scope=/project/<id>&relative=true`. Expect `artifact:delete` and `tag:delete` in the response. Needs authentication only. | [1][19][20] |
| Native soft delete / restore | No. Recovery means re-pushing the manifest, which works only while blobs survive GC. | [7] |
| Preferred auth type | `basic` with a **project-level robot account**, e.g. `robot$team-a+tidekeeper` (fictitious). | [8][9][31] |

## 1. Go SDK and no-SDK alternative

- **Official SDK:** none is referenced in the Harbor docs consulted [35]. A generated Go client may exist, but it is **UNVERIFIED** and not
  recommended: it would add a large generated surface for about 8 endpoints.
- **No-SDK alternative (recommended):** the swagger declares only `basic` security for `/api/v2.0` [1]. Robot
  accounts work "via an OCI client or the Harbor API" [8]. The whole adapter is therefore plain HTTPS + basic auth +
  JSON, with no request signing and no token exchange. Endpoints needed (all from [1]):
  - `GET /projects/{project_name_or_id}` (optional, to get `project_id`)
  - `GET /projects/{project_name}/repositories`
  - `GET /projects/{project_name}/repositories/{repository_name}/artifacts`
  - `GET …/artifacts/{reference}` and `GET …/artifacts/{reference}/accessories`
  - `DELETE …/artifacts/{reference}` and `DELETE …/artifacts/{reference}/tags/{tag_name}`
  - `GET /users/current/permissions`
  - `GET /systeminfo`, which has a `harbor_version` field [1]
- **Cost:** typed structs for `Artifact`, `Tag`, `Reference`, `Accessory` and `Permission`; parsing `Link` and
  `X-Total-Count`; double URL-encoding of repository names (see §2). Binary baseline for stdlib only: 6.2 MB, 0 modules
  (project measurement, 2026-12-17).
- **Recommendation:** stdlib `net/http`. No security-sensitive flow (signing, token exchange) is involved because
  basic auth goes directly to the Harbor API over TLS. The OVH API, which uses signed requests [25], is not needed for
  retention (see "OVHcloud specifics").

## 2. Naming and structure

- **Pull reference:** `<harbor-host>/<project>/<repository>[:tag|@digest]`. A repository may contain slashes. In the
  REST API path, slashes in `repository_name` must be "encode[d] twice over with URL encoding. e.g. a/b -> a%2Fb ->
  a%252Fb" [1].
- **Project:** contains all the repositories of an application. You cannot push before the project exists [27].
  `project_name` maxLength is 255 [1]. Other character rules for Harbor project names are **UNVERIFIED**, so tidekeeper
  should validate project + repository with the OCI `<name>` regex
  `[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(\/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*` [34].
- **Self-hosted endpoint:** any HTTPS base URL, e.g. `https://harbor.example.com`. API base path `/api/v2.0` [1].
- **OVH endpoint:** the registry `url` field is returned by the OVH API/CLI [25][33]. The only documented example has
  the shape `xxxxx.c1.gra9.container.registry.ovh.net` [30]. Generalising it to
  `<id>.<cluster>.<region>.container.registry.ovh.net` is **UNVERIFIED**, so do not validate OVH hosts with a strict regex.
- **Suggested config (fictitious values):**

```yaml
registries:
  - name: harbor-main
    provider: harbor            # or: ovh
    endpoint: https://harbor.example.com
    auth:
      type: basic
      usernameFrom: { secretKeyRef: { name: tidekeeper-harbor, key: username } }  # robot$team-a+tidekeeper
      passwordFrom: { secretKeyRef: { name: tidekeeper-harbor, key: password } }
    repositories:
      - project: team-a
        repository: "web/frontend"   # validated with the OCI <name> regex; "/" encoded twice in API paths
```

## 3. Listing

- **Projects:** `GET /projects`, filterable with `q`, `name`, `public`, `owner` and `with_detail`. Paginated [1].
- **Repositories:** `GET /projects/{project_name}/repositories`. Each item has `artifact_count`, `pull_count`,
  `creation_time` and `update_time` [1].
- **Artifacts:** `GET /projects/{p}/repositories/{r}/artifacts` [1].
  - Fields: `digest`, `size`, `push_time`, `pull_time`, `type` ("image, chart, etc"), `media_type`,
    `manifest_media_type`, `artifact_type`, `project_id`, `references[]`, `tags[]`, `accessories[]`, `annotations`.
  - Query flags: `with_tag` (default true), `with_accessory`, `with_immutable_status`, `with_label`. 2.16 also has
    `with_inherited_accessory`.
  - Filters in `q`: `tags=*` lists only tagged artifacts, `tags=nil` only untagged ones.
- **Tags:** `Tag` has `name`, `push_time`, `pull_time` and `immutable`. `immutable` is filled only with
  `with_immutable_status=true` [1].
- **Indexes:** `references[]` entries carry `child_digest`, `platform` and `annotations` [1]. Source code: the List
  and Count operations do **not** return "artifacts that [are] referenced by others and without tags" [18]. Untagged
  index children are therefore reachable only through their parent's `references`.
- **Accessories** (cosign/notation signatures, SBOMs, etc.):
  - Returned with `with_accessory=true` or `GET …/artifacts/{reference}/accessories` [1].
  - Fields: `digest`, `type`, `size`, `subject_artifact_digest`, `subject_artifact_repo` [1].
  - Harbor links a cosign signature to its subject artifact, so retention and immutability rules extend to the
    signature [12].
- **Pagination:** `page` (default 1) and `page_size` (default 10, **maximum 100**). Responses carry `X-Total-Count` and
  `Link` ("refers to the previous page and next page") [1]. Follow `Link` `rel="next"`. The exact `Link` format is
  **UNVERIFIED** (not specified in [1]).
- **Size semantics:** `size` is documented only as "The size of the artifact" [1]. Whether it sums layers (shared
  layers counted once or several times) is **UNVERIFIED**. Do not report it as reclaimable space.
- **Date semantics:** `push_time` is the push time to this Harbor. For replicated artifacts it may be the replication
  time (**UNVERIFIED**). The value of `pull_time` for an artifact that was never pulled is **UNVERIFIED** (possibly a
  zero timestamp). Treat zero or empty as "never pulled".
- **`pull_time` accuracy** (source code [15][21][22] unless noted):
  - **HEAD requests never update `pull_time`**, and neither do pulls made with Harbor's replication user agent.
  - Updates are cached in memory and flushed every 10 s by default (`ARTIFACT_PULL_ASYNC_FLUSH_DURATION`). A crash can
    lose the latest pull times (inference from the async design).
  - `PULL_TIME_UPDATE_DISABLE=true` disables pull-time updates instance-wide [22].
  - Vulnerability scanners update `pull_time` unless the admin enables "Retain image last pull time on scanning"
    (`SCANNER_SKIP_UPDATE_PULL_TIME`) [11][22].
  - Nodes that already cache an image (for example `imagePullPolicy: IfNotPresent`) do not contact the registry, so
    running workloads can show an old `pull_time`. This is an inference. It is why tidekeeper's Kubernetes in-use check
    must stay authoritative over `pull_time`.

## 4. Deletion

- **Delete artifact:** `DELETE /projects/{p}/repositories/{r}/artifacts/{reference}`. "The reference can be digest or
  tag" [1]. It "will delete its manifest and all associated tags" [3]. Responses: 200 on success, 404 if absent (use
  404 as idempotent success), 401/403 [1]. Always pass a **digest**: passing a tag still deletes the whole artifact
  and every other tag on it [3].
- **Untag ("detag"):** `DELETE /projects/{p}/repositories/{r}/artifacts/{reference}/tags/{tag_name}`, 200 / 404
  [1]. It removes one tag "without deleting the artifact digest and all other existing tags". An artifact can end up
  with no tags and remain visible [4]. Tags removed from an index are not removed from its children [4].
- **OCI Distribution delete** (`/v2`, source code):
  - `DELETE /v2/<name>/manifests/<digest>` is routed and returns **202** [14][15].
  - Delete **by tag** is rejected with `UNSUPPORTED` [15], which Harbor maps to **400** [23].
  - The Harbor docs confirm that `cosign clean` does not work because "Harbor has chosen not to implement tag deletion"
    [12].
  - Untag is therefore available only through the Harbor REST API.
- **Index semantics:**
  - An artifact referenced by an OCI index cannot be deleted until every index referencing it is deleted [3]. Source
    code: Harbor answers `412` with the message "the deleting artifact is referenced by others" [18][23].
  - Deleting an index also deletes children that no other index references. Children shared with another index are
    kept [3].
- **Referrers / signatures:**
  - "All the signatures associated with a signed artifact … will be deleted if the signed artifact is deleted" [12].
  - Source code: hard-reference accessories are removed together with their subject [18].
  - A signature can also be deleted on its own [12].
  - Harbor implements the OCI referrers API: `GET /v2/<name>/referrers/<digest>`, built from accessories, with
    `artifactType` filtering and `Link` pagination [14][16].
- **Immutable tags:**
  - An artifact holding an immutable tag "cannot be deleted". Other, non-immutable tags on the same artifact can still
    be removed [6].
  - Source code: tag deletion checks immutability and fails with code `PRECONDITION` [17], i.e. HTTP **412** [23].
    Artifact deletion removes the root's tags through the same check [18].
  - Risk: in source code, an index's children are deleted *before* the root's tags are checked [18]. Whether the
    request is transactional, so that no partial delete happens, is **UNVERIFIED**.
  - Mitigation: list with `with_immutable_status=true` and skip any artifact that has an immutable tag, before calling
    delete.
- **Read-only mode:** an admin can set Harbor to read-only, which "prevents … the deletion of repositories and tags"
  [11]. The HTTP status returned is **UNVERIFIED**.
- **Space:** "When you delete images from Harbor, space is not automatically freed up. You must run garbage
  collection" [7].

## 5. Rate limits and errors

- **Self-hosted Harbor:** the swagger defines no `429` response and no rate-limit headers [1]. No API rate limit is
  documented. Any limit would come from a reverse proxy in front of Harbor (**UNVERIFIED** per deployment).
- **OVH MPR:**
  - Plans cap concurrent connections: S = 15, M = 45, L = 90 [24].
  - The OVH API plan model has `registryLimits.parallelRequest`, "Parallel requests on Docker image API (/v2 Docker
    registry API)" [33].
  - Whether the limit also applies to `/api/v2.0`, and whether excess requests get 429, 503 or queueing, is **UNVERIFIED**.
  - Recommendation: bounded concurrency (default ≤ 4, configurable), and exponential backoff on 429/502/503/504.
- **Error codes** (status mapping from source code [23]):
  - 401 unauthenticated, 403 forbidden, 404 not found.
  - 412 for `PRECONDITION` (immutable) and `ViolateForeignKeyConstraint` (referenced by an index).
  - 400 for `UNSUPPORTED`.
- **Error body:** `Errors` with an `errors[]` array; inspect it on 412 [1].

## 6. Native lifecycle / retention policies

- **Tag retention** [5]:
  - Defined per project, up to 15 rules, combined with OR logic. Each rule filters by repository, by quantity (count
    or period, by push or pull time), and by tag pattern, with an "untagged artifacts" checkbox.
  - Rules express what to *retain*: everything not retained is deleted.
  - Matching is per tag, but deletion is per artifact. If any tag of an artifact is retained, the whole artifact is
    kept.
- **Garbage collection** [7]:
  - Manual or scheduled (hourly / daily / weekly / cron). Has a dry-run.
  - Includes a 2-hour window protecting recently uploaded blobs.
  - Optional **"Allow garbage collection on untagged artifacts"**, which deletes untagged artifacts before sweeping.
- **GC and signatures:** GC "can't see accessory artifacts", so it does not remove untagged signatures on their own
  [12].
- **OVH:** proxy-cache projects get a default 7-day retention policy [36]. The product page advertises "automated
  deletion" through retention policies [24].
- **Coexistence risks and recommendations:**
  1. Native retention and tidekeeper can both delete. Native rules **do not know about Kubernetes usage** and can delete
     images that tidekeeper would protect. If a project has a native retention policy, tidekeeper should warn (or fail,
     configurable) in `plan`. Project metadata exposes `retention_id` [1]. Whether a robot account with only artifact
     permissions can read it is **UNVERIFIED**.
  2. With "GC on untagged artifacts" enabled, every artifact tidekeeper *untags* is **deleted at the next GC** [7].
     Untag then becomes a delayed delete that skips tidekeeper's in-use check at deletion time. Document this, and in
     `plan`, flag untag actions on Harbor as "may be deleted by GC".
  3. Immutability rules [6] are a useful guard: tidekeeper should treat 412 as "protected, skip", not as a failure.

## 7. Delete permission verification (D13)

- **API:** `GET /api/v2.0/users/current/permissions?scope=<scope>&relative=true` returns `[{resource, action}]` [1].
- **Semantics** (source code [19][20]):
  - The handler calls only `RequireAuthenticated`. It walks the policies of the namespace parsed from `scope`, keeps
    those the current security context `Can` perform, and has no side effects.
  - The scope must be `/project/<numeric project id>`: the regex `^/project/([^/]*)/?` plus an integer parse.
    Project *names* are rejected.
- **Getting the project ID:** take `project_id` from any artifact in the listing [1], or call
  `GET /projects/{name}` (needs "Read Project" [8]).
- **Expected entries for tidekeeper** (with `relative=true`): `{resource: "artifact", action: "delete"}` and
  `{resource: "tag", action: "delete"}`. Resource and action names come from the RBAC constants [13].
- **Robot accounts:** the handler uses the generic security context, so robot accounts should work. Confirming this
  against a live instance is **UNVERIFIED**.
- **Permission needed for the check:** authentication only [19].
- **Scope of the answer:** a positive answer proves the RBAC permission. It does not prove that delete will succeed:
  immutable tags, index references and read-only mode can still block it (§4).

## 8. Authentication

| tidekeeper type | How it works | Status | Source |
|---|---|---|---|
| `basic` (project robot account) | Name `robot$<project>+<name>` (example from OVH: `robot$my-project+replication`) plus a secret, sent as HTTP basic auth to `/api/v2.0`. Created by a project admin. Expiry set at creation, "Never Expired" possible. The secret is shown once, and can be refreshed. | **Preferred** | [1][9][31] |
| `basic` (system robot account) | Admin-created. Can cover several projects or "all projects", and can hold system permissions. | Supported, for multi-project setups only | [8] |
| `basic` (OIDC user + CLI secret) | When Harbor auth mode is OIDC, a user can use their CLI secret as the password. The secret is tied to a human, and regenerating it invalidates the old one. | Discouraged | [1][10] |
| `basic` (local user / OVH admin) | Local DB user or the OVH-generated admin. Over-privileged. | Discouraged (blocked unless explicit exception) | [25][27] |

- **Minimum robot permissions** (permission names from the Permission References table [8]):
  - Read-only (`plan`): List Repository, List Artifact, Read Artifact, List Tag, List Accessory. Add Read Project only
    if `project_id` is not taken from the listing.
  - Apply: the read-only set plus **Delete Artifact** and **Delete Tag**.
  - Do not grant Push or Pull unless recovery (re-push) is enabled.
- **Robot defaults:** robots expire after 30 days by default (system setting "Robot Token Expiration (Days)"), and
  the prefix is configurable (default `robot$`) [8]. tidekeeper should surface `expires_at` [1] if it can read it, and
  log clear 401 errors.
- **Kubernetes:** no ServiceAccount annotations. Credentials come from a Secret.

## 9. Soft delete and recovery

- **No soft delete or trash.** GC cannot be undone: "Harbor will not restore any artifact that has already been
  garbage collected" [7].
- **Recovery from tidekeeper's record** (manifest JSON + tags):
  1. `PUT /v2/<project>/<repo>/manifests/<digest>` with the original bytes and media type. Then re-create each tag with
     `PUT …/manifests/<tag>` or `POST …/artifacts/{reference}/tags` [1].
  2. This requires the **Push Repository** permission (which needs Pull) [8], plus Create Tag.
  3. It works only while the referenced blobs still exist, i.e. before GC sweeps them. GC protects only blobs uploaded
     in the last 2 hours [7].
  4. Whether Harbor rejects a manifest whose blobs are gone (the OCI spec allows `MANIFEST_BLOB_UNKNOWN` [34]) is
     **UNVERIFIED**.
  5. Indexes must be restored children first. Accessories (signatures) are lost unless their manifests were also
     recorded.

## 10. Open questions

Answered by §11: the robot-account permission check, index deletion atomicity, the `Link` format and the
zero `pull_time`.

- Behaviour differences between Harbor 2.15.1 (OVH) and the 2.16.0 swagger (e.g. `with_inherited_accessory`):
  confirm against the `v2.15.1` swagger.
- Whether `/users/current/permissions` works for robot accounts: confirm against a test Harbor (e.g. the official
  Harbor installer in CI).
- Atomicity of index deletion when the root has an immutable tag (§4): confirm with a test.
- `Link` header format, zero-value `pull_time`, and whether `size` includes layers: confirm with a test.
- OVH: whether the generated admin can run GC and has system-admin rights. The OVH API has `setAsAdmin` [33] but no
  GC doc was found. Also how the concurrency limit surfaces (status code), and whether OVH schedules GC itself. Confirm
  with OVH docs or support.
- Read-only mode error status.
- Whether an official Go client for the Harbor API exists and is maintained (not needed for the recommended approach).

## 11. Verified against a live Harbor (v2.16.0, 2026-12-23)

Measured with the official online installer (`make harbor-up`, Docker, amd64 images) by `make test-harbor`
(`test/harbor/`) and by hand. Responses are recorded in `test/fixtures/http/harbor/`.

- **Listing:** `Link: <…?page=2&page_size=2&…>; rel="next"` on every page but the last, which has only
  `rel="prev"`. `X-Total-Count` counts top-level artifacts only.
- **Untagged index children** are not in the listing, as the source says. `GET …/artifacts/{digest}` returns them
  (tags `null`).
- **Never pulled:** `pull_time` is `0001-01-01T00:00:00.000Z` on tags and artifacts.
- **Image creation date:** `extra_attrs.created` carries the image config's `created` (`null` when absent). The adapter
  uses `push_time` anyway (ADR 0042).
- **Permissions:** `GET /users/current/permissions?scope=/project/<id>&relative=true` works for a project robot
  account and lists exactly its grants, for example `{resource: artifact, action: delete}`.
- **Reading one repository** (`GET /projects/{p}/repositories/{r}`) needs `repository:read`, which a minimal robot
  lacks (403). The repository listing filtered with `q=name=<project>/<name>` needs only `repository:list` and carries
  `project_id`.
- **Project visibility:** `GET /projects` also lists public projects. A public project the robot has no grant on
  answers its repository listing with `200 []`; a private one with `403 FORBIDDEN`.
- **412 bodies:** `PRECONDITION` "the tag locked-1 configured as immutable, cannot be deleted" (artifact delete and
  untag alike), and `VIOLATE_FOREIGN_KEY_CONSTRAINT` "the deleting artifact is referenced by others" (index child).
- **Atomicity:** deleting an index that holds an immutable tag fails with 412 and leaves the index and both children
  in place.
- **Untag:** `DELETE …/artifacts/{tag}/tags/{tag}` removes the tag and keeps the artifact; repeating it gives 404.
- **Delete:** `DELETE …/artifacts/{digest}` gives 200, then 404.
- **Robot account for `tidekeeper apply`:** `repository:list`, `repository:pull`, `artifact:list`, `artifact:read`,
  `tag:list`, `artifact:delete`, `tag:delete`; plus `repository:push` to publish usage snapshots to the registry.

Still open: Harbor 2.15.1 (OVH) differences, read-only mode status code, behaviour behind a rate-limiting proxy, and
everything OVH-specific.

## OVHcloud specifics

- **What it is:** a managed Harbor with Harbor UI and API [24][26]. OVH runs and patches it. The customer manages
  content, access and backups ("Implement a backup policy for Registry images": customer) [32].
- **Harbor version:** "All new Private Registry services expose Harbor **2.15.1**. We regularly backport security and
  performance patches" (FAQ, updated 2026-07-01) [26]. The OVH API `Registry` object has a `version` field [33]. Read
  it, or `GET /api/v2.0/systeminfo` [1], at startup and log it.
- **Plans** [24][25]:

  | Plan | Storage | Concurrent connections | SLA | Vulnerability scanner |
  |---|---|---|---|---|
  | S (Small) | up to 200 GB | 15 | 99.9% (1-AZ and 3-AZ) | no |
  | M (Medium) | up to 200 GB (as stated on the product page) | 45 | 99.9% (1-AZ) / 99.99% (3-AZ) | Trivy |
  | L (Large) | up to 5 TB | 90 | 99.9% (1-AZ) / 99.99% (3-AZ) | Trivy |

  Regions: AP-SOUTH-MUM, BHS, DE, GRA (1-AZ), EU-SOUTH-MIL, EU-WEST-PAR (3-AZ) [26]. You can move to a larger plan at
  any time without data loss [26].
- **Endpoint format:** the `url` comes from the console "Access URL", from `ovhcloud cloud managed-registry get`, or
  from `GET /cloud/project/{serviceName}/containerRegistry` [25][33]. Example shape: `xxxxx.c1.gra9.container.registry.ovh.net`
  [30]. Use it as `endpoint: https://<url>`. IP restrictions can apply separately to management (UI/API) and registry
  traffic [30][33]. tidekeeper's egress IP may need allow-listing.
- **Getting credentials:**
  1. Console → Managed Private Registry → "Generate access credentials" → "Regenerate admin password". This shows the
     username, password and Access URL once [25].
  2. Alternatives: `ovhcloud cloud managed-registry users create`, or Terraform
     `ovh_cloud_project_containerregistry_user` [25].
  3. Use these credentials **only** to log in to Harbor and create a project robot account for tidekeeper (§8).
- **IAM and OIDC modes:**
  - Enabling OVHcloud IAM auth removes all existing Harbor users, but "existing robot accounts remain functional" and
    new ones can still be created [28].
  - An external OIDC provider can be configured through the OVH API (`…/openIdConnect`) [29].
  - Robot accounts are therefore the stable choice under every auth mode.
- **OVH API vs Harbor API:**
  - The **OVH API** (`/cloud/project/{serviceName}/containerRegistry…`) needs OVH application key, secret and consumer
    key [25]. It manages the *service*: create/delete, plan, users (`users`, `setAsAdmin`), OIDC, IAM, IP restrictions
    [33].
  - The **Harbor API** manages *content*: projects, artifacts, tags, robots, retention, GC [1].
  - tidekeeper needs only the Harbor API. `provider: ovh` differs from `harbor` only in defaults: lower default
    concurrency (plan limits) and a version check expecting 2.15.x.
- **GC on MPR:** no OVH doc found about GC scheduling or customer access to GC (**UNVERIFIED**). Harbor requires a
  system-level GC permission [8].

## Sources

All consulted 2026-12-17.

1. Harbor API swagger v2.16.0 — <https://github.com/goharbor/harbor/blob/v2.16.0/api/v2.0/swagger.yaml>
2. Harbor release v2.16.0 — <https://github.com/goharbor/harbor/releases/tag/v2.16.0>
3. Harbor docs 2.16 — Deleting Artifacts — <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/deleting-artifact/>
4. Harbor docs 2.16 — Detagging Artifacts — <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/deleting-tags/>
5. Harbor docs 2.16 — Create Tag Retention Rules — <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/create-tag-retention-rules/>
6. Harbor docs 2.16 — Tag Immutability Rules — <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/create-tag-immutability-rules/>
7. Harbor docs 2.16 — Garbage Collection — <https://goharbor.io/docs/2.16.0/administration/garbage-collection/>
8. Harbor docs 2.16 — System Robot Accounts (incl. Permission References, expiry, prefix) — <https://goharbor.io/docs/2.16.0/administration/robot-accounts/>
9. Harbor docs 2.16 — Project Robot Accounts — <https://goharbor.io/docs/2.16.0/working-with-projects/project-configuration/create-robot-accounts/>
10. Harbor docs 2.16 — OIDC authentication (CLI secret) — <https://goharbor.io/docs/2.16.0/administration/configure-authentication/oidc-auth/>
11. Harbor docs 2.16 — General settings (read-only, retain pull time on scanning) — <https://goharbor.io/docs/2.16.0/administration/general-settings/>
12. Harbor docs 2.16 — Sign Artifacts with Cosign or Notation — <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/sign-images/>
13. Harbor source — RBAC constants — <https://github.com/goharbor/harbor/blob/v2.16.0/src/common/rbac/const.go>
14. Harbor source — `/v2` routes — <https://github.com/goharbor/harbor/blob/v2.16.0/src/server/registry/route.go>
15. Harbor source — `/v2` manifest handlers (DELETE by digest only, pull event) — <https://github.com/goharbor/harbor/blob/v2.16.0/src/server/registry/manifest.go>
16. Harbor source — referrers handler — <https://github.com/goharbor/harbor/blob/v2.16.0/src/server/registry/referrers.go>
17. Harbor source — tag controller (immutable → PRECONDITION) — <https://github.com/goharbor/harbor/blob/v2.16.0/src/controller/tag/controller.go>
18. Harbor source — artifact controller (delete, list semantics) — <https://github.com/goharbor/harbor/blob/v2.16.0/src/controller/artifact/controller.go>
19. Harbor source — users API handler (`GetCurrentUserPermissions`) — <https://github.com/goharbor/harbor/blob/v2.16.0/src/server/v2.0/handler/user.go>
20. Harbor source — project RBAC namespace (`/project/<id>`) — <https://github.com/goharbor/harbor/blob/v2.16.0/src/common/rbac/project/namespace.go>
21. Harbor source — artifact event handler (async pull time) — <https://github.com/goharbor/harbor/blob/v2.16.0/src/controller/event/handler/internal/artifact.go>
22. Harbor source — config metadata (`PULL_TIME_UPDATE_DISABLE`, `SCANNER_SKIP_UPDATE_PULL_TIME`) — <https://github.com/goharbor/harbor/blob/v2.16.0/src/lib/config/metadata/metadatalist.go>
23. Harbor source — error → HTTP status mapping — <https://github.com/goharbor/harbor/blob/v2.16.0/src/lib/http/error.go>
24. OVHcloud — Managed Private Registry product page — <https://www.ovhcloud.com/en/public-cloud/managed-private-registry/>
25. OVHcloud docs — Creating a private registry — <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/creation> (also <https://help.ovhcloud.com/csm/en-public-cloud-private-registry-creation?id=kb_article_view&sysparm_article=KB0050328>)
26. OVHcloud docs — FAQ Managed Private Registry — <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/managed-private-registry-faq>
27. OVHcloud docs — Managing users and projects — <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/managing-users-projects>
28. OVHcloud docs — Configure access control using OVHcloud IAM — <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/managed-private-registry-iam-authentication>
29. OVHcloud docs — Configure authentication via an OIDC provider — <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/configure-oidc-provider-authentication>
30. OVHcloud docs — Adding IP restrictions — <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/add-ip-restrictions>
31. OVHcloud docs — Replicating a Managed Private Registry (robot account naming, permissions) — <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/configure-replication>
32. OVHcloud docs — MPR Responsibility model — <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/responsibility-model>
33. OVHcloud API console, `/cloud` section (containerRegistry endpoints and models `Registry`, `Plan`, `Limits`) — <https://api.eu.ovhcloud.com/console/?section=/cloud&branch=v1> (schema: <https://eu.api.ovh.com/v1/cloud.json>)
34. OCI Distribution Specification v1.1.1 — <https://github.com/opencontainers/distribution-spec/blob/v1.1.1/spec.md>
35. Harbor docs 2.16 index — <https://goharbor.io/docs/2.16.0/>
36. OVHcloud docs — Configuring Proxy Cache (default 7-day retention) — <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/configure-proxy-cache>

<!-- Reference definitions for the numbered citations above. -->

[1]: <https://github.com/goharbor/harbor/blob/v2.16.0/api/v2.0/swagger.yaml>
[2]: <https://github.com/goharbor/harbor/releases/tag/v2.16.0>
[3]: <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/deleting-artifact/>
[4]: <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/deleting-tags/>
[5]: <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/create-tag-retention-rules/>
[6]: <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/create-tag-immutability-rules/>
[7]: <https://goharbor.io/docs/2.16.0/administration/garbage-collection/>
[8]: <https://goharbor.io/docs/2.16.0/administration/robot-accounts/>
[9]: <https://goharbor.io/docs/2.16.0/working-with-projects/project-configuration/create-robot-accounts/>
[10]: <https://goharbor.io/docs/2.16.0/administration/configure-authentication/oidc-auth/>
[11]: <https://goharbor.io/docs/2.16.0/administration/general-settings/>
[12]: <https://goharbor.io/docs/2.16.0/working-with-projects/working-with-images/sign-images/>
[13]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/common/rbac/const.go>
[14]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/server/registry/route.go>
[15]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/server/registry/manifest.go>
[16]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/server/registry/referrers.go>
[17]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/controller/tag/controller.go>
[18]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/controller/artifact/controller.go>
[19]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/server/v2.0/handler/user.go>
[20]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/common/rbac/project/namespace.go>
[21]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/controller/event/handler/internal/artifact.go>
[22]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/lib/config/metadata/metadatalist.go>
[23]: <https://github.com/goharbor/harbor/blob/v2.16.0/src/lib/http/error.go>
[24]: <https://www.ovhcloud.com/en/public-cloud/managed-private-registry/>
[25]: <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/creation>
[26]: <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/managed-private-registry-faq>
[27]: <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/managing-users-projects>
[28]: <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/managed-private-registry-iam-authentication>
[29]: <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/configure-oidc-provider-authentication>
[30]: <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/add-ip-restrictions>
[31]: <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/configure-replication>
[32]: <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/responsibility-model>
[33]: <https://api.eu.ovhcloud.com/console/?section=/cloud&branch=v1>
[34]: <https://github.com/opencontainers/distribution-spec/blob/v1.1.1/spec.md>
[35]: <https://goharbor.io/docs/2.16.0/>
[36]: <https://docs.ovhcloud.com/en/guides/public-cloud/containers-orchestration/managed-private-registry/configure-proxy-cache>
