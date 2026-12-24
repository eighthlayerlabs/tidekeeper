# ACR — Managed identity

- Provider: `acr` — authType: `managed-identity` — status: **supported**
- Facts and sources: [`docs/providers/acr.md`](../../providers/acr.md) §8; adapter: ADR 0004, 0035.
- Written with the adapter (F5, 2026-12-22); reviewed in F12. The `init` wizard and the setup
  skill render this same content.

## Requirements

- tidekeeper runs on an Azure service with managed identities (VM, VM scale set, Container Apps,
  Container Instances…). Inside AKS prefer `workload-identity`.
- System-assigned identity, or a user-assigned one selected with `params.clientId`.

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
az identity create --name tidekeeper --resource-group my-rg --location westeurope
PRINCIPAL_ID="$(az identity show --name tidekeeper --resource-group my-rg --query principalId --output tsv)"
# attach the identity to the VM / container app that runs tidekeeper, then:
```

```sh
ACR_ID="$(az acr show --name myregistry --query id --output tsv)"
az role assignment create --assignee-object-id "$PRINCIPAL_ID" --assignee-principal-type ServicePrincipal \
  --role AcrPull --scope "$ACR_ID"
# apply only (RBAC mode):
az role assignment create --assignee-object-id "$PRINCIPAL_ID" --assignee-principal-type ServicePrincipal \
  --role AcrDelete --scope "$ACR_ID"
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` (system-assigned) | `{authType: managed-identity}` |
| config | `registries[].authRef` (user-assigned) | `{authType: managed-identity, params: {clientId: <client-id>}}` |

Complete example: [`examples/acr/valid/managed-identity.yaml`](../../../examples/acr/valid/managed-identity.yaml).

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
| `microsoft entra token: ManagedIdentityCredential: ... no managed identity endpoint` | Not running on an Azure service with a managed identity | Use `workload-identity` in AKS, `client-secret`/`client-cert` elsewhere |
| Token for the wrong identity | Several user-assigned identities attached | Set `params.clientId` |
| `permission denied by the registry` | Missing role, or the role assignment has not propagated yet (up to 10 minutes) | Check the role on the registry scope; wait and retry |
| `registry does not expose a repository catalog; set discovery.repositories` | No catalog permission (scope-map tokens never have it; ABAC needs Catalog Lister) | List repositories in `discovery.repositories` |
| Some manifests show `protected` with `immutable` | Locked tag or manifest (`deleteEnabled` or `writeEnabled` false) | Intended: tidekeeper never touches locked artifacts |

## Sources

Consulted 2026-12-22 unless noted. Facts about ACR itself: [`docs/providers/acr.md`](../../providers/acr.md).

- Deploy and configure AKS with Microsoft Entra Workload ID — <https://learn.microsoft.com/en-us/azure/aks/workload-identity-deploy-cluster>
- ACR authentication with service principals — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-auth-service-principal>
- Non-Microsoft Entra token-based repository permissions — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-token-based-repository-permissions>
- ACR built-in roles overview (2026-12-17) — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-rbac-built-in-roles-overview>
