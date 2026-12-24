# Generic OCI — Docker config file

- Provider: `oci` — authType: `docker-config` — status: **supported (inline credentials only)**
- Facts and sources: [`docs/providers/oci.md`](../../providers/oci.md), section 8; decisions:
  [ADR 0033](../../adr/0033-oci-adapter-and-discovery.md).
- Written with the adapter (F4, 2026-12-22); reviewed in F12. The `init` wizard and the setup
  skill render this same content.

## Requirements

- A Docker `config.json` whose `auths` contains an entry for the registry endpoint. Keys may
  carry a scheme or path (`https://registry.example.com/v1/`); the host must match `endpoint`.
- Supported entry fields, in this order: `registrytoken` (bearer access token),
  `identitytoken` (OAuth2 refresh token), `auth` (base64 `user:password`), `username` +
  `password`.
- **Credential helpers (`credsStore`, `credHelpers`) are not supported**: they run external
  programs, absent from tidekeeper's distroless images. A helper entry for the registry is an
  error, not a silent fallback to anonymous access.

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

1. Produce a config with inline credentials, for example a Kubernetes
   `kubernetes.io/dockerconfigjson` Secret, or `docker login` on a machine without a credential
   store configured.
2. Mount it read-only (mode 0400) or pass its content through an environment variable.

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: docker-config, secretRefs: {config: {file: /var/run/secrets/registry/.dockerconfigjson}}}` |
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
| `docker config has no inline credentials for this registry: credential helpers ... are not supported` | The file relies on `credsStore`/`credHelpers` | Generate a config with inline `auths` |
| `docker config has no inline credentials for this registry (host)` | No `auths` key matches the endpoint | Check the host and port in the key |
| `docker config: invalid JSON` | Wrong file or truncated secret | Check the mounted file; the error never echoes its content |
| `permission denied by the registry` (exit 60 for the registry) | Wrong credentials, or the identity lacks `pull` on a repository | Check the credentials with `docker login` / `oras repo tags`; grant `pull` |
| `registry does not expose a repository catalog; set discovery.repositories` | `/v2/_catalog` is missing or restricted (it is not part of the OCI spec) | List the repositories in `registries[].discovery.repositories` |
| `x509: certificate signed by unknown authority` | Private CA | Set `registries[].transport.caFile` to the CA bundle (PEM) |
| `operation not supported by the registry` during apply | Deletes disabled (distribution: `storage.delete.enabled: false` → 405 `UNSUPPORTED`) | Enable deletes on the registry, or keep tidekeeper in plan mode |
