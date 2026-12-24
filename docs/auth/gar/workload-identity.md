# GAR — Workload Identity Federation for GKE

- Provider: `gar` — authType: `workload-identity` — status: **preferred**
- Facts and sources: [`docs/providers/gar.md`](../../providers/gar.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

## Requirements

- A GKE cluster with Workload Identity Federation for GKE enabled, and a Kubernetes
  ServiceAccount (KSA) for tidekeeper. Tokens come from the GKE metadata server; there is no
  secret to store.
- Leave `GOOGLE_APPLICATION_CREDENTIALS` unset. If it is set, it must point to a Workload
  Identity Federation credential configuration (`external_account`, see [`oidc`](oidc.md));
  a service account key there is refused (that is [`key-file`](key-file.md)).
- Artifact Registry has no usable catalog for tidekeeper: `discovery.repositories` is
  **required**. Repositories are `<project>/<repository>/<image>` on `<location>-docker.pkg.dev`
  and `<project>/<image>` on `gcr.io`, `us.gcr.io`, `eu.gcr.io`, `asia.gcr.io`.

## Minimum permissions

Grant on each Artifact Registry repository (or higher):

| Mode | Role |
|---|---|
| plan (read-only) | `roles/artifactregistry.reader` |
| apply (delete/untag) | `roles/artifactregistry.repoAdmin` (smallest predefined role with `versions.delete` and `tags.delete`; `writer` has neither), or the custom role below |

Least-privilege custom role: `artifactregistry.repositories.get`, `dockerimages.list`,
`versions.list`, `versions.get`, `versions.delete`, `tags.list`, `tags.delete`,
`packages.list` (all prefixed `artifactregistry.`), plus
`artifactregistry.repositories.downloadArtifacts` if manifests are fetched through the Docker
endpoint.

`preflight` calls `testIamPermissions` on the repository: `artifactregistry.versions.delete`
granted → ok (it says so when `tags.delete` is missing: untag would fail); missing → denied.
Whether IAM deny policies and conditional bindings are reflected is **UNVERIFIED**.

## Steps

Grant the role directly to the KSA principal (fictitious project `my-project`, number
`123456789012`, repository `apps` in `europe-west1`, namespace and KSA `tidekeeper`):

```sh
gcloud artifacts repositories add-iam-policy-binding apps \
  --project=my-project --location=europe-west1 \
  --role=roles/artifactregistry.repoAdmin \
  --member='principal://iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/my-project.svc.id.goog/subject/ns/tidekeeper/sa/tidekeeper'
```

For `gcr.io` hosts the repository is named after the host, in location `us`, `europe` or
`asia` (for example `--location=europe eu.gcr.io`).

Or impersonate an IAM service account: grant it the role above, grant the KSA
`roles/iam.workloadIdentityUser` on it, and annotate the KSA:

```sh
gcloud iam service-accounts add-iam-policy-binding tidekeeper@my-project.iam.gserviceaccount.com \
  --role=roles/iam.workloadIdentityUser \
  --member='principal://iam.googleapis.com/projects/123456789012/locations/global/workloadIdentityPools/my-project.svc.id.goog/subject/ns/tidekeeper/sa/tidekeeper'
kubectl -n tidekeeper annotate serviceaccount tidekeeper \
  iam.gke.io/gcp-service-account=tidekeeper@my-project.iam.gserviceaccount.com
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: workload-identity}` |
| config | `registries[].discovery.repositories` | `[my-project/apps/web, my-project/apps/api]` |
| ServiceAccount (impersonation only) | annotation `iam.gke.io/gcp-service-account` | `tidekeeper@my-project.iam.gserviceaccount.com` |

## Verify

```sh
tidekeeper-gar preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| metadata server token error | Workload Identity Federation for GKE not enabled on the cluster or node pool | enable it, or use [`oidc`](oidc.md) outside GKE |
| `GOOGLE_APPLICATION_CREDENTIALS must be a Workload Identity Federation configuration (external_account)` | the variable points to a key or another file | unset it, or point it to an `external_account` configuration |
| `403` listing a repository | role missing on that repository, or wrong principal (namespace/KSA) | check the binding's `principal://` member |
| `delete-permission` denied: `artifactregistry.versions.delete missing` | only `reader` granted | grant `repoAdmin` or the custom role; fine for plan |
| `delete-permission` ok with `no tags.delete` | custom role without `tags.delete` | add `artifactregistry.tags.delete` for untag rules |
| `provider gar has no repository catalog` | `discovery.repositories` missing | list the repositories |
