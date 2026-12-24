# ACR — Repository-scoped token (scope map)

- Provider: `acr` — authType: `static-token` — status: **supported**
- Facts and sources: [`docs/providers/acr.md`](../../providers/acr.md) §8; adapter: ADR 0004, 0035.
- Written with the adapter (F5, 2026-12-22); reviewed in F12. The `init` wizard and the setup
  skill render this same content.

## Requirements

- An ACR token with a scope map (non-Entra credentials): a token **name** and a token
  **password**. Tokens cannot list the catalog: `discovery.repositories` is required.
- Scope map actions: `metadata/read` and `content/read` for plan; `content/delete` for apply.
  Which action authorises **untag** is unverified (`docs/providers/acr.md` §10): grant
  `metadata/write` too if untag rules are used and untag fails with `permission denied`.

## Minimum permissions

| Mode | Scope-map actions per repository |
|---|---|
| plan | `metadata/read`, `content/read` |
| apply | plus `content/delete` |

## Steps

```sh
az acr scope-map create --name tidekeeper --registry myregistry \
  --repository team-a/web metadata/read content/read content/delete \
  --description "tidekeeper retention"
az acr token create --name tidekeeper-token --registry myregistry --scope-map tidekeeper
az acr token credential generate --name tidekeeper-token --registry myregistry \
  --expiration-in-days 90 --password1 --query 'passwords[0].value' --output tsv
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `authRef` | `{authType: static-token, params: {username: tidekeeper-token}, secretRefs: {token: {env: REGISTRY_TOKEN}}}` |
| config | `discovery.repositories` | `[team-a/web]` (tokens cannot list the catalog) |

Complete example: [`examples/acr/valid/scope-map-token.yaml`](../../../examples/acr/valid/scope-map-token.yaml).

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
| Phase 4: `requires a username` | Token name missing | `params.username` is the token name |
| `permission denied` on one repository | Repository not in the scope map | `az acr scope-map update --add-repository` |
| `permission denied by the registry` | Missing role, or the role assignment has not propagated yet (up to 10 minutes) | Check the role on the registry scope; wait and retry |
| `registry does not expose a repository catalog; set discovery.repositories` | No catalog permission (scope-map tokens never have it; ABAC needs Catalog Lister) | List repositories in `discovery.repositories` |
| Some manifests show `protected` with `immutable` | Locked tag or manifest (`deleteEnabled` or `writeEnabled` false) | Intended: tidekeeper never touches locked artifacts |

## Sources

Consulted 2026-12-22 unless noted. Facts about ACR itself: [`docs/providers/acr.md`](../../providers/acr.md).

- Deploy and configure AKS with Microsoft Entra Workload ID — <https://learn.microsoft.com/en-us/azure/aks/workload-identity-deploy-cluster>
- ACR authentication with service principals — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-auth-service-principal>
- Non-Microsoft Entra token-based repository permissions — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-token-based-repository-permissions>
- ACR built-in roles overview (2026-12-17) — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-rbac-built-in-roles-overview>
