# GHCR — Classic PAT or GITHUB_TOKEN

- Provider: `ghcr` — authType: `static-token` — status: **only option**
- Facts and sources: [`docs/providers/ghcr.md`](../../providers/ghcr.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

## Requirements

- A classic personal access token (outside GitHub Actions) or the workflow `GITHUB_TOKEN`
  (inside Actions). Fine-grained PATs and GitHub App tokens are **not supported** by GitHub
  Packages.
- The token's user must hold the package `admin` role to delete (granted automatically to the
  publisher; organization owners have it too). With `GITHUB_TOKEN`, the repository needs
  `admin` on the package: automatic if the workflow published it, otherwise grant it in the
  package's "Manage Actions access".
- If the organization enforces SSO, authorize the token for SSO.
- GHCR has no catalog: `discovery.repositories` is **required**, as `<owner>/<package>`
  (for example `example-org/tools/cli` is owner `example-org`, package `tools/cli`).
- The token is long-lived: set an expiration date and plan the rotation.

## Minimum permissions

| Mode | Classic PAT scopes |
|---|---|
| plan (read-only) | `read:packages` |
| apply (delete) | `read:packages`, `delete:packages`, plus the package `admin` role |
| usage snapshots in the registry (`collect --publish`) | add `write:packages` |

`repo` is not needed. GHCR has no untag. With `GITHUB_TOKEN`, the workflow sets
`permissions: packages: read|write`; deletion through `GITHUB_TOKEN` is a GitHub public preview
and the level it needs (`write`) is **UNVERIFIED**.

`preflight` reads the `X-OAuth-Scopes` response header: `delete:packages` missing → denied;
scopes present → "not verifiable", because no API exposes the caller's package role. A token
without that header (for example `GITHUB_TOKEN`; whether it sends it is **UNVERIFIED**) is
also "not verifiable".

## Steps

GitHub: **Settings → Developer settings → Personal access tokens → Tokens (classic) →
Generate new token**, tick `read:packages` and `delete:packages`, set an expiration, copy the
token (shown once). Check its scopes (fictitious token):

```sh
curl -sI -H 'Authorization: Bearer <token>' https://api.github.com/user | grep -i '^x-oauth-scopes'
# x-oauth-scopes: delete:packages, read:packages
```

Store it in a Kubernetes Secret:

```sh
kubectl -n tidekeeper create secret generic tidekeeper-ghcr --from-literal=token='<token>'
```

In GitHub Actions, use the workflow token instead:

```yaml
permissions:
  packages: write
env:
  REGISTRY_TOKEN: ${{ secrets.GITHUB_TOKEN }}
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: static-token, secretRefs: {token: {env: REGISTRY_TOKEN}}}` |
| config | `registries[].discovery.repositories` | `[example-org/web, example-org/tools/cli]` |
| Kubernetes Secret | `token` | the classic PAT |

`params.username` is optional: GitHub ignores it and tidekeeper defaults to `tidekeeper`.

## Verify

```sh
tidekeeper-ghcr preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `401` | wrong, expired or revoked token | create a new classic PAT |
| `403` on an organization package | SSO not authorized for the token | authorize the token for the organization's SSO |
| `delete-permission` denied: `token scopes lack delete:packages` | PAT without `delete:packages` | regenerate the PAT with `delete:packages` (fine for plan) |
| `delete-permission` not verifiable | expected: the package `admin` role cannot be read | make sure the user (or repository) has `admin` on the package; with `preflight.requireVerifiedDeletePermission` this fails by design |
| `authType … not supported by provider ghcr` | `workload-identity`, `oidc` or another type | use `static-token`; GitHub Packages documents no other option |
| `provider ghcr has no repository catalog` | `discovery.repositories` missing | list `<owner>/<package>` repositories explicitly |
| first `403` during `apply` stops the registry | the user lacks `admin` on that package | grant the package role, or remove the package from the list |
