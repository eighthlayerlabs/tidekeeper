# GAR — Metadata server (Compute Engine)

- Provider: `gar` — authType: `managed-identity` — status: **supported**
- Facts and sources: [`docs/providers/gar.md`](../../providers/gar.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

## Requirements

- tidekeeper runs on a Compute Engine VM (or another host with the Google metadata server) with
  an attached service account. tidekeeper uses the metadata server only: it ignores
  `GOOGLE_APPLICATION_CREDENTIALS`.
- tidekeeper requests the `cloud-platform` scope; the VM's access scopes must allow it.
- On GKE prefer [`workload-identity`](workload-identity.md).
- `discovery.repositories` is **required**. Repositories are `<project>/<repository>/<image>` on
  `<location>-docker.pkg.dev` and `<project>/<image>` on `gcr.io` hosts.

## Minimum permissions

Grant on each Artifact Registry repository, to the VM's service account:

| Mode | Role |
|---|---|
| plan (read-only) | `roles/artifactregistry.reader` |
| apply (delete/untag) | `roles/artifactregistry.repoAdmin`, or the least-privilege custom role from [`docs/providers/gar.md`](../../providers/gar.md) §8 |

`preflight` calls `testIamPermissions` on the repository (`artifactregistry.versions.delete`,
`artifactregistry.tags.delete`): granted → ok, `versions.delete` missing → denied. Whether IAM
deny policies and conditional bindings are reflected is **UNVERIFIED**.

## Steps

Grant the role to the VM's service account (fictitious names):

```sh
gcloud artifacts repositories add-iam-policy-binding apps \
  --project=my-project --location=europe-west1 \
  --role=roles/artifactregistry.repoAdmin \
  --member='serviceAccount:tidekeeper@my-project.iam.gserviceaccount.com'
```

For `gcr.io` hosts the repository is named after the host, in location `us`, `europe` or
`asia` (for example `--location=europe eu.gcr.io`).

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: managed-identity}` |
| config | `registries[].discovery.repositories` | `[my-project/apps/web, my-project/apps/api]` |

## Verify

```sh
tidekeeper-gar preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| metadata server token error | not running on Compute Engine, or no service account attached | attach a service account, or use another authType |
| `403` with a valid identity | VM access scopes exclude `cloud-platform`, or role missing on the repository | allow `cloud-platform`; grant the role |
| `delete-permission` denied: `artifactregistry.versions.delete missing` | only `reader` granted | grant `repoAdmin` or the custom role; fine for plan |
| `delete-permission` ok with `no tags.delete` | custom role without `tags.delete` | add `artifactregistry.tags.delete` for untag rules |
| `provider gar has no repository catalog` | `discovery.repositories` missing | list the repositories |
