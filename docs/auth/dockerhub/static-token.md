# Docker Hub — Organization or personal access token

- Provider: `dockerhub` — authType: `static-token` — status: **preferred**
- Facts and sources: [`docs/providers/dockerhub.md`](../../providers/dockerhub.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

## Requirements

- One of:
  - an **organization access token** (OAT) for organization namespaces: needs a Docker Team or
    Business plan; up to 10 (Team) or 100 (Business) tokens per organization, up to 50
    repositories per token, optional expiry up to 1 year; or
  - a **personal access token** (PAT): required for personal namespaces; one permission level
    for every repository the account can access, with no per-repository restriction.
- Docker Hub has no catalog: `discovery.repositories` is **required**, as `<namespace>/<name>`.
- Listing resolves tags with `HEAD` only, so it does not count as pulls.
- Docker Hub has no untag: rules can only delete.

## Minimum permissions

| Mode | OAT scopes | PAT access level |
|---|---|---|
| plan (read-only) | `scope-repository-list` (organization), `scope-repository-read`, `scope-tag-read` | Repo Read-only |
| apply (delete) | the above plus `scope-tag-admin`, `scope-image-delete` | Repo Read, Write, Delete |

`scope-image-delete` also includes push and pull. The API scope string behind the PAT level
"Repo Read, Write, Delete" is presumably `repo:admin` (**UNVERIFIED**). Exchanging an OAT with
the organization name at the raw registry token endpoint is inferred from `docker login`
(**UNVERIFIED**).

`preflight` reads the repository's `permissions{read, write, admin}` from the Hub API: neither
`write` nor `admin` → denied; otherwise "not verifiable", because Hub exposes no delete flag
and the token scopes are unknown.

## Steps

Organization access token: as an organization owner, create an access token in the
organization's Docker Hub settings, choose the repositories and the scopes above, set an
expiry and copy the token.

Personal access token: create it in the account's Docker Hub settings with the access level
above and copy the token.

Store it in a Kubernetes Secret (fictitious value):

```sh
kubectl -n tidekeeper create secret generic tidekeeper-dockerhub --from-literal=token='<token>'
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config (OAT) | `registries[].authRef` | `{authType: static-token, params: {organization: example-org}, secretRefs: {token: {env: REGISTRY_TOKEN}}}` |
| config (PAT) | `registries[].authRef` | `{authType: static-token, params: {username: example-user}, secretRefs: {token: {env: REGISTRY_TOKEN}}}` |
| config | `registries[].discovery.repositories` | `[example-org/web, example-org/api]` |
| Kubernetes Secret | `token` | the OAT or PAT |

For a PAT the user name may also come from a secret: `secretRefs: {username: {env: …}}`.

## Verify

```sh
tidekeeper-dockerhub preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `set authRef.params.organization … or username …` | neither parameter set | `organization` for an OAT, `username` for a PAT |
| `401` | wrong or expired token, or an OAT configured with `username` (or a PAT with `organization`) | use `organization` for an OAT and `username` for a PAT; regenerate if expired |
| `403` on a repository | the OAT does not cover that repository | add it to the token (max 50 per token) |
| `delete-permission` denied: `neither write nor admin` | read-only token | add `scope-tag-admin` and `scope-image-delete` (OAT) or "Read, Write, Delete" (PAT); fine for plan |
| `delete-permission` not verifiable | expected on Docker Hub | with `preflight.requireVerifiedDeletePermission` this fails by design |
| `provider dockerhub has no repository catalog` | `discovery.repositories` missing | list `<namespace>/<name>` repositories |
