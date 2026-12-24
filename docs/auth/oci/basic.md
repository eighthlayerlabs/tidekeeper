# Generic OCI — Basic credentials

- Provider: `oci` — authType: `basic` — status: **supported**
- Facts and sources: [`docs/providers/oci.md`](../../providers/oci.md), section 8; decisions:
  [ADR 0033](../../adr/0033-oci-adapter-and-discovery.md).
- Written with the adapter (F4, 2026-12-22); reviewed in F12. The `init` wizard and the setup
  skill render this same content.

## Requirements

- A user name and password (or a robot/service account) accepted by the registry.
- TLS. Basic credentials over plain HTTP are rejected unless the endpoint is loopback.
- If the registry challenges with `Bearer`, the same credentials are exchanged at its token
  realm (distribution token flow); tidekeeper handles both challenges.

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

1. Create a dedicated account in the registry for tidekeeper, read-only for plan.
2. Store the password where the process can read it: an environment variable or a file
   (Kubernetes Secret mounted read-only, mode 0400).
3. Reference it from the configuration; never write it inline (phase 4 rejects that).

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: basic, params: {username: tidekeeper}, secretRefs: {password: {env: REGISTRY_PASSWORD}}}` |
| config | user name as a secret instead | `secretRefs: {username: {file: /var/run/secrets/registry/username}, password: {file: /var/run/secrets/registry/password}}` |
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
| `secretRefs.password: environment variable REGISTRY_PASSWORD: secret missing or empty` | Variable not exported in the process environment | Export it, or mount the Secret and use `file:` |
| `authType basic would send credentials in clear text` (exit 30) | `transport.plainHTTP` with a non-loopback endpoint | Use TLS (`transport.caFile` for private CAs) |
| `permission denied by the registry` (exit 60 for the registry) | Wrong credentials, or the identity lacks `pull` on a repository | Check the credentials with `docker login` / `oras repo tags`; grant `pull` |
| `registry does not expose a repository catalog; set discovery.repositories` | `/v2/_catalog` is missing or restricted (it is not part of the OCI spec) | List the repositories in `registries[].discovery.repositories` |
| `x509: certificate signed by unknown authority` | Private CA | Set `registries[].transport.caFile` to the CA bundle (PEM) |
| `operation not supported by the registry` during apply | Deletes disabled (distribution: `storage.delete.enabled: false` → 405 `UNSUPPORTED`) | Enable deletes on the registry, or keep tidekeeper in plan mode |
