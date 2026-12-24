# ACR — Admin user

- Provider: `acr` — authType: `basic` — status: **discouraged (blocked unless `allowDiscouragedAuth`)**
- Facts and sources: [`docs/providers/acr.md`](../../providers/acr.md) §8; adapter: ADR 0004, 0035.
- Written with the adapter (F5, 2026-12-22); reviewed in F12. The `init` wizard and the setup
  skill render this same content.

## Requirements

- The registry admin user enabled. It has full push, pull and delete rights on the whole
  registry, there is one per registry, and it bypasses RBAC: use it only during a migration.
- `allowDiscouragedAuth` with a reason (validation fails without it, exit 40).

## Minimum permissions

Not configurable: the admin user can do everything.

## Steps

```sh
az acr update --name myregistry --admin-enabled true
az acr credential show --name myregistry --query 'passwords[0].value' --output tsv
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `authRef` | `{authType: basic, params: {username: myregistry}, secretRefs: {password: {env: REGISTRY_PASSWORD}}, allowDiscouragedAuth: {reason: admin user until the identity migration}}` |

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
| `authType "basic" is discouraged for acr` (exit 40) | Missing exception | Add `allowDiscouragedAuth`, or better, move to `workload-identity` |
| `permission denied` | Admin user disabled or password rotated | Re-enable or update the secret |
| `permission denied by the registry` | Missing role, or the role assignment has not propagated yet (up to 10 minutes) | Check the role on the registry scope; wait and retry |
| `registry does not expose a repository catalog; set discovery.repositories` | No catalog permission (scope-map tokens never have it; ABAC needs Catalog Lister) | List repositories in `discovery.repositories` |
| Some manifests show `protected` with `immutable` | Locked tag or manifest (`deleteEnabled` or `writeEnabled` false) | Intended: tidekeeper never touches locked artifacts |

## Sources

Consulted 2026-12-22 unless noted. Facts about ACR itself: [`docs/providers/acr.md`](../../providers/acr.md).

- Deploy and configure AKS with Microsoft Entra Workload ID — <https://learn.microsoft.com/en-us/azure/aks/workload-identity-deploy-cluster>
- ACR authentication with service principals — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-auth-service-principal>
- Non-Microsoft Entra token-based repository permissions — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-token-based-repository-permissions>
- ACR built-in roles overview (2026-12-17) — <https://learn.microsoft.com/en-us/azure/container-registry/container-registry-rbac-built-in-roles-overview>
