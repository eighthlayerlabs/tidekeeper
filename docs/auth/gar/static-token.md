# GAR — Short-lived OAuth access token

- Provider: `gar` — authType: `static-token` — status: **ad hoc only**
- Facts and sources: [`docs/providers/gar.md`](../../providers/gar.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

## Requirements

- An OAuth access token for a Google identity. Its lifetime is about **60 minutes** and
  tidekeeper does not refresh it: use it only for one-off `plan`/`preflight` runs from a
  workstation, never for scheduled runs.
- `discovery.repositories` is **required**. Repositories are `<project>/<repository>/<image>` on
  `<location>-docker.pkg.dev` and `<project>/<image>` on `gcr.io` hosts.

## Minimum permissions

Grant on each Artifact Registry repository, to the identity that issues the token:

| Mode | Role |
|---|---|
| plan (read-only) | `roles/artifactregistry.reader` |
| apply (delete/untag) | `roles/artifactregistry.repoAdmin`, or the least-privilege custom role from [`docs/providers/gar.md`](../../providers/gar.md) §8 |

`preflight` calls `testIamPermissions` on the repository (`artifactregistry.versions.delete`,
`artifactregistry.tags.delete`): granted → ok, `versions.delete` missing → denied.

## Steps

Print a token for the active `gcloud` identity and pass it through an environment variable:

```sh
export REGISTRY_TOKEN="$(gcloud auth print-access-token)"
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: static-token, secretRefs: {token: {env: REGISTRY_TOKEN}}}` |
| config | `registries[].discovery.repositories` | `[my-project/apps/web, my-project/apps/api]` |

## Verify

```sh
tidekeeper-gar preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `401` | the token expired (about one hour) | print a new token; for long runs use another authType |
| `403` listing a repository | the identity lacks the role on that repository | grant `reader` (plan) or `repoAdmin` (apply) |
| `delete-permission` denied: `artifactregistry.versions.delete missing` | only `reader` granted | grant `repoAdmin` or the custom role; fine for plan |
| `provider gar has no repository catalog` | `discovery.repositories` missing | list the repositories |
