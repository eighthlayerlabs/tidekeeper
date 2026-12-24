# Generic OCI — Static bearer token

- Provider: `oci` — authType: `static-token` — status: **supported**
- Facts and sources: [`docs/providers/oci.md`](../../providers/oci.md), section 8; decisions:
  [ADR 0033](../../adr/0033-oci-adapter-and-discovery.md).
- Written with the adapter (F4, 2026-12-22); reviewed in F12. The `init` wizard and the setup
  skill render this same content.

## Requirements

- A pre-issued **access token** that the registry accepts directly as
  `Authorization: Bearer <token>`. tidekeeper does not refresh it: when it expires, listing fails
  with `permission denied` until the secret is rotated.
- OAuth2 refresh tokens are accepted through `docker-config` (`identitytoken`), not here.

## Minimum permissions

Permissions are registry-specific; the OCI spec defines none. With distribution's token
authentication the scopes are:

| Mode | Scopes |
|---|---|
| plan (read-only) | `repository:<name>:pull` for each repository; `registry:catalog:*` only without `discovery.repositories` |
| apply (delete/untag) | plus `repository:<name>:delete` (distribution maps `DELETE` to the `delete` action) |

Zot authorization policies use the actions `read` (plan) and `delete` (apply). distribution's
`htpasswd` backend has no per-action permissions: every authenticated user can delete.

## Steps

1. Issue a token for a dedicated identity with the scopes above, with the shortest lifetime
   your rotation allows.
2. Store it in an environment variable or a mounted file.

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: static-token, secretRefs: {token: {env: REGISTRY_TOKEN}}}` |
| chart values | see [the chart's identity section](../../../charts/tidekeeper/README.md#identity) | — |

## Verify

```sh
tidekeeper-oci validate --config config.yaml           # offline: references exist, no plain secrets
tidekeeper-oci inventory --config config.yaml --registry <name> --pretty   # lists without deleting
```

`tidekeeper-oci preflight --config config.yaml` (phase 6) checks DNS, TCP and TLS, that the
registry accepts the credentials, clock skew and that the repositories exist. It reads delete
permission from the registry token for up to ten repositories, and warns when it cannot be
verified. It changes nothing.

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `permission denied by the registry` after a while | Token expired | Rotate the secret; prefer `basic` with a robot account when the registry has a token realm |
| Phase 4: `looks like a secret in plain text` | Token written into `params` | Move it to `secretRefs.token` |
| `permission denied by the registry` (exit 60 for the registry) | Wrong credentials, or the identity lacks `pull` on a repository | Check the credentials with `docker login` / `oras repo tags`; grant `pull` |
| `registry does not expose a repository catalog; set discovery.repositories` | `/v2/_catalog` is missing or restricted (it is not part of the OCI spec) | List the repositories in `registries[].discovery.repositories` |
| `x509: certificate signed by unknown authority` | Private CA | Set `registries[].transport.caFile` to the CA bundle (PEM) |
| `operation not supported by the registry` during apply | Deletes disabled (distribution: `storage.delete.enabled: false` → 405 `UNSUPPORTED`) | Enable deletes on the registry, or keep tidekeeper in plan mode |
