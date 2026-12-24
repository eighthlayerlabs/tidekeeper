# Generic OCI — Client certificate (mTLS)

- Provider: `oci` — authType: `client-cert` — status: **supported**
- Facts and sources: [`docs/providers/oci.md`](../../providers/oci.md), section 8; decisions:
  [ADR 0033](../../adr/0033-oci-adapter-and-discovery.md).
- Written with the adapter (F4, 2026-12-22); reviewed in F12. The `init` wizard and the setup
  skill render this same content.

## Requirements

- The registry (or its TLS-terminating proxy) requires client certificates: distribution
  `http.tls.clientcas`, Zot mTLS, or an ingress with client authentication.
- A PEM certificate and its PEM private key (RSA, ECDSA or Ed25519) for tidekeeper.
- Usually a private CA: set `transport.caFile` so the server certificate verifies.

## Minimum permissions

Permissions are registry-specific; the OCI spec defines none. With mTLS the registry maps the
certificate identity to permissions; with distribution's token authentication the scopes are:

| Mode | Scopes |
|---|---|
| plan (read-only) | `repository:<name>:pull` for each repository; `registry:catalog:*` only without `discovery.repositories` |
| apply (delete/untag) | plus `repository:<name>:delete` (distribution maps `DELETE` to the `delete` action) |

Zot authorization policies use the actions `read` (plan) and `delete` (apply). distribution's
`htpasswd` backend has no per-action permissions: every authenticated user can delete.

## Steps

1. Issue a client certificate for tidekeeper from the CA the registry trusts.
2. Store certificate and key as files (Kubernetes Secret of type `kubernetes.io/tls`, mounted
   read-only, key mode 0400).
3. Reference both, and the server CA bundle if it is private.

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: client-cert, secretRefs: {cert: {file: /var/run/secrets/registry/tls.crt}, key: {file: /var/run/secrets/registry/tls.key}}}` |
| config | `registries[].transport` | `{caFile: /etc/tidekeeper/registry-ca.pem}` |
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
| `client certificate: tls: private key does not match public key` | Certificate and key from different pairs | Mount the matching pair |
| `remote error: tls: certificate required` | The certificate was not sent (wrong authType) or not accepted | Use `authType: client-cert`; check the CA the registry trusts |
| `transport.caFile ...: no PEM certificate found` | The file is not a PEM certificate bundle | Point `caFile` at the CA certificate, not a key |
| `permission denied by the registry` (exit 60 for the registry) | Wrong credentials, or the identity lacks `pull` on a repository | Check the credentials with `docker login` / `oras repo tags`; grant `pull` |
| `registry does not expose a repository catalog; set discovery.repositories` | `/v2/_catalog` is missing or restricted (it is not part of the OCI spec) | List the repositories in `registries[].discovery.repositories` |
| `x509: certificate signed by unknown authority` | Private CA | Set `registries[].transport.caFile` to the CA bundle (PEM) |
| `operation not supported by the registry` during apply | Deletes disabled (distribution: `storage.delete.enabled: false` → 405 `UNSUPPORTED`) | Enable deletes on the registry, or keep tidekeeper in plan mode |
