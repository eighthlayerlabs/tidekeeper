# DigitalOcean — Personal access token with custom scopes

- Provider: `digitalocean` — authType: `static-token` — status: **preferred**
- Facts and sources: [`docs/providers/digitalocean.md`](../../providers/digitalocean.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

## Requirements

- A DigitalOcean personal access token created with **Custom Scopes** (not the `api:read` /
  `api:write` aliases) and an expiration date. DigitalOcean has no OIDC or workload identity
  for its API.
- Team-role changes can remove permissions from existing tokens: re-run `preflight` after them.
- Endpoint `registry.digitalocean.com`; repositories are `<registry>/<repository>`. The catalog
  is available, so `discovery.repositories` is optional.

## Minimum permissions

| Mode | Custom scopes |
|---|---|
| plan (read-only) | `registry:read` |
| apply (delete/untag) | `registry:read`, `registry:delete` |

**Warning:** `registry:delete` also authorizes deleting whole repositories and the registry
itself (`DELETE /v2/registries/{name}`). tidekeeper only ever calls the delete-digest and
delete-tag endpoints, but the token itself can do more: keep it in a Secret only tidekeeper
reads. Garbage collection (`registry:update`) is not needed.

`preflight` cannot read token scopes (DigitalOcean has no introspection endpoint): a token that
can read the registry is "not verifiable"; one that cannot read is denied.

## Steps

In the DigitalOcean control panel, generate a personal access token with Custom Scopes
`registry:read` and `registry:delete` and an expiration, and copy it (shown once). Check that
it can read the registry (fictitious values):

```sh
curl -s -H 'Authorization: Bearer <token>' https://api.digitalocean.com/v2/registries/example-registry
```

Store it in a Kubernetes Secret:

```sh
kubectl -n tidekeeper create secret generic tidekeeper-do --from-literal=token='<token>'
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].endpoint` | `registry.digitalocean.com` |
| config | `registries[].authRef` | `{authType: static-token, secretRefs: {token: {env: REGISTRY_TOKEN}}}` |
| config (optional) | `registries[].discovery.repositories` | `[example-registry/web, example-registry/team/api]` |
| Kubernetes Secret | `token` | the personal access token |

## Verify

```sh
tidekeeper-do preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `401` | wrong, expired or revoked token | generate a new token |
| `delete-permission` denied: `the token cannot read the registry (registry:read)` | token without `registry:read`, or a team-role change | regenerate the token with the custom scopes above |
| `delete-permission` not verifiable | expected: scopes are not exposed | with `preflight.requireVerifiedDeletePermission` this fails by design |
| first `401`/`403` during `apply` stops the registry | token without `registry:delete` | add `registry:delete` (regenerate the token) |
| endpoint error mentioning `registry.digitalocean.com` | another host configured | DigitalOcean has a single endpoint |
| `DigitalOcean repositories are <registry>/<repository>` | repository without the registry name | prefix the registry name |
