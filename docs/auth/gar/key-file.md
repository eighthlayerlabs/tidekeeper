# GAR — Service account JSON key

- Provider: `gar` — authType: `key-file` — status: **discouraged, blocked unless exception**
- Facts and sources: [`docs/providers/gar.md`](../../providers/gar.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

Google: service account keys "are a security risk", so "choose a more secure alternative".
Prefer [`workload-identity`](workload-identity.md) or [`oidc`](oidc.md).

## Requirements

- A service account and a JSON key for it (`type: service_account`). tidekeeper loads it as a
  service account key only; any other credential type is refused.
- An explicit exception in the config: `authRef.allowDiscouragedAuth: {reason: …}`. Without it
  validation fails with `authType "key-file" is discouraged`.
- The key is a long-lived secret: plan the rotation.
- `discovery.repositories` is **required**. Repositories are `<project>/<repository>/<image>` on
  `<location>-docker.pkg.dev` and `<project>/<image>` on `gcr.io` hosts.

## Minimum permissions

Grant on each Artifact Registry repository, to the service account:

| Mode | Role |
|---|---|
| plan (read-only) | `roles/artifactregistry.reader` |
| apply (delete/untag) | `roles/artifactregistry.repoAdmin`, or the least-privilege custom role from [`docs/providers/gar.md`](../../providers/gar.md) §8 |

`preflight` calls `testIamPermissions` on the repository (`artifactregistry.versions.delete`,
`artifactregistry.tags.delete`): granted → ok, `versions.delete` missing → denied. Whether IAM
deny policies and conditional bindings are reflected is **UNVERIFIED**.

## Steps

Fictitious names:

```sh
gcloud iam service-accounts create tidekeeper --project=my-project
gcloud artifacts repositories add-iam-policy-binding apps \
  --project=my-project --location=europe-west1 \
  --role=roles/artifactregistry.repoAdmin \
  --member='serviceAccount:tidekeeper@my-project.iam.gserviceaccount.com'
gcloud iam service-accounts keys create key.json \
  --iam-account=tidekeeper@my-project.iam.gserviceaccount.com
kubectl -n tidekeeper create secret generic tidekeeper-gar --from-file=keyFile=key.json
rm key.json
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: key-file, secretRefs: {keyFile: {file: /var/run/secrets/tidekeeper/keyFile}}, allowDiscouragedAuth: {reason: "runner outside Google Cloud without federation"}}` |
| config | `registries[].discovery.repositories` | `[my-project/apps/web, my-project/apps/api]` |
| Kubernetes Secret | `keyFile` | the service account JSON key |

## Verify

```sh
tidekeeper-gar preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `authType "key-file" is discouraged for gar` | no exception | use a federated authType, or set `allowDiscouragedAuth` with a reason |
| `keyFile must be a service account key` | the file is an `external_account` configuration or malformed | use [`oidc`](oidc.md) for federation configurations; otherwise create a new key |
| `401` / invalid grant | the key was deleted or disabled | create a new key |
| `delete-permission` denied: `artifactregistry.versions.delete missing` | only `reader` granted | grant `repoAdmin` or the custom role; fine for plan |
| `provider gar has no repository catalog` | `discovery.repositories` missing | list the repositories |
