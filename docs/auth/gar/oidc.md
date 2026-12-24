# GAR — Workload Identity Federation (credential configuration file)

- Provider: `gar` — authType: `oidc` — status: **supported**
- Facts and sources: [`docs/providers/gar.md`](../../providers/gar.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

For Kubernetes outside GKE and other clouds. On GKE prefer
[`workload-identity`](workload-identity.md).

## Requirements

- A Workload Identity Federation pool and OIDC provider that trusts the issuer of the token
  tidekeeper presents (for example the cluster's ServiceAccount issuer).
- A credential configuration file (`type: external_account`), which "doesn't contain a private
  key", mounted from a ConfigMap, and `GOOGLE_APPLICATION_CREDENTIALS` pointing to it. The file
  reads the subject token from a path, for example a projected ServiceAccount token at
  `/var/run/service-account/token`.
- If `GOOGLE_APPLICATION_CREDENTIALS` holds anything other than an `external_account`
  configuration (for example a service account key) tidekeeper refuses it. If the variable is
  unset, tidekeeper falls back to the GKE/GCE metadata server.
- `discovery.repositories` is **required**. Repositories are `<project>/<repository>/<image>` on
  `<location>-docker.pkg.dev` and `<project>/<image>` on `gcr.io` hosts.

## Minimum permissions

Grant on each Artifact Registry repository, to the federated principal (or to the service
account it impersonates):

| Mode | Role |
|---|---|
| plan (read-only) | `roles/artifactregistry.reader` |
| apply (delete/untag) | `roles/artifactregistry.repoAdmin`, or the least-privilege custom role from [`docs/providers/gar.md`](../../providers/gar.md) §8 |

`preflight` calls `testIamPermissions` on the repository (`artifactregistry.versions.delete`,
`artifactregistry.tags.delete`): granted → ok, `versions.delete` missing → denied. Whether IAM
deny policies and conditional bindings are reflected is **UNVERIFIED**.

## Steps

Create the credential configuration (fictitious project number, pool and provider):

```sh
gcloud iam workload-identity-pools create-cred-config \
  projects/123456789012/locations/global/workloadIdentityPools/example-pool/providers/example-cluster \
  --credential-source-file=/var/run/service-account/token \
  --output-file=gcp-credentials.json
kubectl -n tidekeeper create configmap tidekeeper-gcp --from-file=gcp-credentials.json
```

Grant the role to the federated principal on the repository (`apps` in `europe-west1`):

```sh
gcloud artifacts repositories add-iam-policy-binding apps \
  --project=my-project --location=europe-west1 \
  --role=roles/artifactregistry.repoAdmin \
  --member='principal://iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/example-pool/subject/system:serviceaccount:tidekeeper:tidekeeper'
```

The `subject/…` value depends on the provider's attribute mapping; the one above is only an
example and is not taken from the research.

Mount the ConfigMap and the token in the pod and set
`GOOGLE_APPLICATION_CREDENTIALS=/etc/tidekeeper/gcp/gcp-credentials.json`.

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: oidc}` |
| config | `registries[].discovery.repositories` | `[my-project/apps/web, my-project/apps/api]` |
| pod environment | `GOOGLE_APPLICATION_CREDENTIALS` | `/etc/tidekeeper/gcp/gcp-credentials.json` |
| ConfigMap | `gcp-credentials.json` | the `external_account` configuration |

## Verify

```sh
tidekeeper-gar preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `GOOGLE_APPLICATION_CREDENTIALS must be a Workload Identity Federation configuration (external_account)` | the file is a service account key or malformed | regenerate with `create-cred-config`; keys belong to [`key-file`](key-file.md) |
| `GOOGLE_APPLICATION_CREDENTIALS: …` file error | the ConfigMap is not mounted at that path | fix the mount or the variable |
| token exchange fails | the subject token file is missing, or the provider does not trust its issuer | check the projected token path and the pool provider |
| `403` listing a repository | role missing, or the `principal://` subject does not match | check the binding's member |
| `delete-permission` denied: `artifactregistry.versions.delete missing` | only `reader` granted | grant `repoAdmin` or the custom role; fine for plan |
| `provider gar has no repository catalog` | `discovery.repositories` missing | list the repositories |
