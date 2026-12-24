# ACR — Service principal with a client secret

- Provider: `acr` — authType: `client-secret` — status: **supported**
- Facts and sources: [`docs/providers/acr.md`](../../providers/acr.md) §8; adapter: ADR 0004, 0035.
- Written with the adapter (F5, 2026-12-22); reviewed in F12. The `init` wizard and the setup
  skill render this same content.

## Requirements

- A service principal (app registration) and a client secret. Secrets expire (default one
  year) and can leak: prefer `workload-identity` or `managed-identity` where available.
- `params.clientId` (appId) and `params.tenantId`; the secret through `secretRefs.clientSecret`.

## Minimum permissions

Which roles apply depends on the registry's role assignment permissions mode
(`docs/providers/acr.md` §8):

| Mode | plan (read-only) | apply (delete, untag) |
|---|---|---|
| RBAC Registry Permissions | `AcrPull` | `AcrPull` + `AcrDelete` |
| RBAC Registry + ABAC Repository Permissions | `Container Registry Repository Reader`, plus `Container Registry Repository Catalog Lister` without `discovery.repositories` | `Container Registry Repository Contributor` (also grants write; no delete-only built-in role) |

Grant plan permissions first; add the apply role only when the registry is meant to be cleaned.

## Steps

```sh
ACR_ID="$(az acr show --name myregistry --query id --output tsv)"
az ad sp create-for-rbac --name tidekeeper --scopes "$ACR_ID" --role acrpull --query password --output tsv
az ad sp list --display-name tidekeeper --query "[].appId" --output tsv      # clientId
# apply only (RBAC mode): add AcrDelete with az role assignment create (see managed-identity guide)
```

Store the password in a Kubernetes Secret or a secret manager; never in the configuration.

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `authRef.params` | `{clientId: <app-id>, tenantId: <tenant-id>}` |
| config | `authRef.secretRefs` | `{clientSecret: {env: AZURE_CLIENT_SECRET}}` or `{clientSecret: {file: /var/run/secrets/acr/client-secret}}` |

Complete example: [`examples/acr/valid/service-principal-secret.yaml`](../../../examples/acr/valid/service-principal-secret.yaml).

## Verify

```sh
tidekeeper-acr validate --config config.yaml                 # offline: phases 1-5
tidekeeper-acr inventory --config config.yaml --registry main --pretty   # lists, never deletes
```

`tidekeeper-acr preflight --config config.yaml` (phase 6) checks DNS, TCP and TLS, that the
registry accepts the credentials, clock skew and that the repositories exist. It reads delete
permission from the registry token for up to ten repositories, and warns when it cannot be
verified. It changes nothing.

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `AADSTS7000215: Invalid client secret` | Wrong or expired secret | Rotate with `az ad sp credential reset` and update the Secret |
| Phase 4: `requires params.clientId` / `params.tenantId` | Missing identifiers | Add them (they are not secret) |
| `permission denied by the registry` | Missing role, or the role assignment has not propagated yet (up to 10 minutes) | Check the role on the registry scope; wait and retry |
| `registry does not expose a repository catalog; set discovery.repositories` | No catalog permission (scope-map tokens never have it; ABAC needs Catalog Lister) | List repositories in `discovery.repositories` |
| Some manifests show `protected` with `immutable` | Locked tag or manifest (`deleteEnabled` or `writeEnabled` false) | Intended: tidekeeper never touches locked artifacts |

## Sources

Consulted 2026-12-22 unless noted. Facts about ACR itself: [`docs/providers/acr.md`](../../providers/acr.md).

- Deploy and configure AKS with Microsoft Entra Workload ID — <https://learn.microsoft.com/en-us/azure/aks/workload-identity-deploy-cluster>
- ACR authentication with service principals — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-auth-service-principal>
- Non-Microsoft Entra token-based repository permissions — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-token-based-repository-permissions>
- ACR built-in roles overview (2026-12-17) — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-rbac-built-in-roles-overview>
