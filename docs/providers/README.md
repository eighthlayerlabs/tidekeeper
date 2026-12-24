# Provider capability matrix

> **Adapter maturity.** `oci`: tested against `registry:3` (F4). `harbor`: tested against a
> local Harbor v2.16.0 (ADR 0042). `acr`: implemented (F5), **experimental**: contract tests use
> fixtures synthesized from the OpenAPI spec, never a real registry. `ghcr`, `dockerhub`,
> `digitalocean`, `gar` and `ecr`: **experimental**, contract-tested against fakes only
> (ADR 0043). Every cloud adapter stays experimental until validated in a sandbox account; that
> validation is a release gate for v1.0 (`docs/status.md`).

Summary of the per-provider research (consulted 2026-12-17). Each cell is backed by sources in
the provider file; "?" means UNVERIFIED there and must be confirmed before implementation.

| Capability | ACR | ECR | GAR (+gcr.io) | GHCR | Docker Hub | DigitalOcean | Harbor / OVH | Generic OCI |
|---|---|---|---|---|---|---|---|---|
| Delete by digest | yes | yes (`BatchDeleteImage`) | yes (`force` removes tags) | yes (package version) | only untagged manifests (403 if referenced) | yes (removes tags) | yes (removes all tags; 412 if referenced by an index) | optional in spec (405 if disabled) |
| Untag without deleting | yes | yes, but removing the **last** tag deletes the image | yes | **no** (not documented) | ? (contradictory docs) | yes | yes (Harbor API only) | optional; distribution: yes |
| Untag may become a delayed delete | yes, if untagged retention policy (preview) is on | n/a | ? | n/a | ? | yes, if "untagged manifests" GC runs | yes, if GC on untagged is enabled | Zot: yes by default |
| Last pull date | no | yes (`lastRecordedPullTime`, ≤24 h lag) | no (only audit logs) | no | yes (`last_pulled`; GET counts as pull, use HEAD) | no | yes (`pull_time`, caveats) | no |
| Size exposed | yes (`imageSize`) | yes | yes | no | yes | yes | yes (`size`, scope ?) | from manifest |
| Delete permission check (D13) | partial (ARM permissions / token claims ?) | partial (`SimulatePrincipalPolicy`, misses repo policy denies for roles) | yes (`testIamPermissions`) | partial (`X-OAuth-Scopes`) | partial (token claims ?) | no | yes (`users/current/permissions`) | partial (JWT `access` claim; opt-in 404 probe) |
| Native soft delete / restore | preview, 1-90 days | archive class (restorable), no soft delete found | no | 30-day restore | no | no | no | no |
| Space reclaimed | async after delete | ? | layers GC'd daily | ? | ? | after GC (read-only window) | after GC | after offline GC |
| Native retention that can delete in-use images | retention policy, `acr purge` | lifecycle policies | cleanup policies | none found | none found | GC "untagged manifests" | tag retention rules | Zot retention |
| Preferred auth | workload identity | IRSA / Pod Identity | WIF for GKE | classic PAT (only option) | org access token | PAT with custom scopes | project robot account | per registry |
| OIDC / workload identity | yes | yes | yes | no | no (Actions-only feature) | no | Harbor OIDC users only | n/a |
| Planned client | azidentity + ACR REST (token exchange: see open question) | aws-sdk-go-v2 config + ecr | x/oauth2/google + REST | net/http | net/http | net/http | net/http | oras-go v2 |

Planner consequences (to implement):

- Rules needing missing data are rejected by `validate` per provider (e.g. `notPulledSinceDays`
  only on ECR, Docker Hub, Harbor).
- When untag can turn into a delete (last tag on ECR; retention/GC settings elsewhere), the plan
  treats it as a delete for safeguards and usage checks and warns.
- Native retention features that ignore usage are detected where readable and reported as
  warnings in `preflight` and `plan`.
- tidekeeper never triggers provider GC modes that delete untagged manifests on its own
  (DigitalOcean "untagged manifests", Harbor GC on untagged); an opt-in may trigger
  "unreferenced blobs only" where available.
