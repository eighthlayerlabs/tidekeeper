# 0043. GHCR, Docker Hub, DigitalOcean, GAR and ECR adapters

- Status: accepted
- Date: 2026-12-24
- Deciders: owner (provider scope ADR 0012, SDK policy ADR 0004, "do everything left without
  asking", 2026-12-24); implementer (mechanics)
- Related: ADR 0003, 0004, 0012, 0013, 0018, 0028, 0029, 0034, 0035, 0042

## Context

F9b adds the cloud providers that cannot run locally. Nothing can be validated against the real
services without accounts (release gate, `docs/status.md`), so every adapter is built from the
official documentation in `docs/providers/*.md`, tested against fakes shaped after it, and
labelled experimental. Unclear behaviours are handled so that the worst outcome is a refused or
failed deletion, never an unexpected one.

## Decision

### Shared pieces

1. **`internal/providers/rest`**: the JSON-over-HTTP client of the REST adapters. Per-request
   authorization, no redirects (credentials never follow one), bodies bounded to 32 MB, 401/403
   as `ErrDenied`, 404 as not found, and rate limits waited out (`Retry-After`, at most 3 waits of
   at most 5 minutes each; longer waits fail).
2. **`oci.ListManifestsFrom`**: the graph walk of the OCI adapter from tags *and* from digests a
   provider API knows (untagged versions), so an untagged index's children are known.
   **`oci.Merge`** takes structure from that graph and dates, tags and sizes from the provider's
   records. **`oci.Head`** resolves a reference with HEAD only.
3. **`NeedsDiscovery`** capability: GHCR, Docker Hub and GAR cannot list repositories without
   knowing the owners or projects, so validation requires `discovery.repositories`.
4. **Dates are each registry's own records** (as in ADR 0042): push or create times for
   `created`, the latest change for `updated`. Times at or before the epoch are unknown
   (ADR 0034).
5. **Deletion is always by digest**, validated before any request: a tag can never reach a
   delete endpoint where it would delete the whole manifest.
6. **`internal/providers/ocitest`**: an in-memory registry for the contract tests (never linked
   into a binary).

### Per provider

| Provider | Listing | Delete / untag | Permission check (ADR 0013) | Module |
|---|---|---|---|---|
| GHCR | Package versions (REST) + graph walked from every version on `ghcr.io` | Delete version by ID; no untag (none documented) | Token scopes from `X-OAuth-Scopes`: missing `delete:packages` is denied; otherwise unverifiable (package admin role not exposed) | root, stdlib |
| Docker Hub | Hub tags API + HEAD per tag (a manifest GET is a pull on Hub); index children from the tags' `images[]`; untagged manifests invisible | Registry DELETE by digest; Hub refuses referenced manifests (reported), a 500 is checked with HEAD; no untag (no documented route) | `permissions` of the repository: neither write nor admin is denied; otherwise unverifiable | root, stdlib |
| DigitalOcean | `/digests` (untagged included) + graph walk; catalog from `/v2/registries` | Only `DELETE …/digests/{digest}` and `DELETE …/tags/{tag}`: the token scope could delete whole repositories | Unverifiable (no scope introspection); denied if the token cannot read | root, stdlib |
| GAR (and `gcr.io`) | Versions and tags (REST v1) + graph walk on the Docker endpoint | `versions.delete?force=true`, waiting for the operation; `tags.delete` | `testIamPermissions`: granted or denied | `providers/gar`, `golang.org/x/oauth2` |
| ECR | `DescribeImages` (any tag status, any storage status) + `BatchGetImage` for index manifests only; catalog from `DescribeRepositories` | `BatchDeleteImage` by digest; untag only while another tag remains (removing the last tag deletes the image in ECR) | Unverifiable (no dry run; policy simulation misses repository policies for roles) | `providers/ecr`, `aws-sdk-go-v2` |

Details that change behaviour:

- **GHCR** fails a repository whose versions are not named by a digest (fail-closed).
- **Docker Hub** never GETs manifests while listing, so neither pull limits nor `last_pulled` are
  touched. Immutable tag rules (RE2) are evaluated locally; any match protects, since whether Hub
  anchors them is unverified. The Hub JWT lives 10 minutes and is renewed after 9.
- **GAR** identities always load with an explicit credential type: `workload-identity` and `oidc`
  accept only an `external_account` configuration (or the metadata server), never a service
  account key. With immutable tags enabled every tagged manifest is protected. Native delete
  cleanup policies are logged as a warning. Upload times before 1970-01-02 (migrated `gcr.io`
  images) are unknown.
- **ECR** may count an index manifest read as a pull, so the last pull time of indexes is
  unknown: pull-date rules never delete an index on ECR's word. Archived images are listed.
  Usage snapshots go through the registry endpoint with an ECR authorization token.

## Consequences

- Every F9b adapter is **experimental** in the README until validated in a sandbox account,
  with the owner's permission (release gate).
- `tidekeeper-ecr` links 23 modules and the all-in-one binary 38, above the 20-module mark of
  ADR 0028; both are the AWS SDK's credential chain (`sts`, `sso`, `ssooidc`, `signin`, `imds`).
- Pending, from the research: warnings for ECR lifecycle policies and replicated deletes, DOCR
  garbage-collection interplay, GHCR's 5,000-download refusal (reported as a failure today),
  and every **UNVERIFIED** item in `docs/providers/*.md` §10.
