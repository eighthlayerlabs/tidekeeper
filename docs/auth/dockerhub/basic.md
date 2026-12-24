# Docker Hub — Username and password

- Provider: `dockerhub` — authType: `basic` — status: **discouraged, blocked unless exception**
- Facts and sources: [`docs/providers/dockerhub.md`](../../providers/dockerhub.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

Prefer [`static-token`](static-token.md): Docker calls password authentication the "least
secure" option, it has no scopes, and it is not available when the organization enforces SSO.

## Requirements

- A Docker Hub account whose password is not subject to SSO enforcement.
- An explicit exception in the config: `authRef.allowDiscouragedAuth: {reason: …}`. Without it
  validation fails with `authType "basic" is discouraged`.
- Docker Hub has no catalog: `discovery.repositories` is **required**, as `<namespace>/<name>`.
- Listing uses `HEAD` only, so it does not count as pulls. Docker Hub has no untag.

## Minimum permissions

| Mode | Account access |
|---|---|
| plan (read-only) | read access to the listed repositories |
| apply (delete) | everything the account can do: a password cannot be scoped |

`preflight` reads the repository's `permissions{read, write, admin}` from the Hub API: neither
`write` nor `admin` → denied; otherwise "not verifiable" (Hub exposes no delete flag).

## Steps

Use a dedicated account, not a personal one, and store its password in a Kubernetes Secret
(fictitious values):

```sh
kubectl -n tidekeeper create secret generic tidekeeper-dockerhub --from-literal=password='<password>'
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: basic, params: {username: example-bot}, secretRefs: {password: {env: REGISTRY_PASSWORD}}, allowDiscouragedAuth: {reason: "legacy account until an OAT is available"}}` |
| config | `registries[].discovery.repositories` | `[example-org/web, example-org/api]` |
| Kubernetes Secret | `password` | the account password |

The user name may also come from a secret: `secretRefs: {username: {env: REGISTRY_USERNAME}}`.

## Verify

```sh
tidekeeper-dockerhub preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `authType "basic" is discouraged for dockerhub` | no exception | switch to `static-token`, or set `allowDiscouragedAuth` with a reason |
| `401` | wrong password, or SSO enforced on the organization | use a PAT or OAT ([`static-token`](static-token.md)) |
| `delete-permission` denied: `neither write nor admin` | the account cannot write the repository | grant the account access, or use a token; fine for plan |
| `delete-permission` not verifiable | expected on Docker Hub | with `preflight.requireVerifiedDeletePermission` this fails by design |
| `provider dockerhub has no repository catalog` | `discovery.repositories` missing | list `<namespace>/<name>` repositories |
