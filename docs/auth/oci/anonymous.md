# Generic OCI — Anonymous access

- Provider: `oci` — authType: `anonymous` — status: **discouraged (blocked unless `allowDiscouragedAuth`)**
- Facts and sources: [`docs/providers/oci.md`](../../providers/oci.md), section 8; decisions:
  [ADR 0033](../../adr/0033-oci-adapter-and-discovery.md).
- Written with the adapter (F4, 2026-12-22); reviewed in F12. The `init` wizard and the setup
  skill render this same content.

## Requirements

- A registry that serves reads (and, for apply, deletes) without authentication. In practice
  only the local test registry (`make registry-up`) or a public read-only mirror (plan only).
- `allowDiscouragedAuth` with a reason; validation fails without it (exit 40) and every run
  warns.
- Plain HTTP additionally needs `transport.plainHTTP` with a reason.

## Minimum permissions

None: anyone who can reach the registry can do what tidekeeper does. Never use it for a registry
that accepts anonymous deletes outside a throwaway test environment.

## Steps

No identity to create. Restrict network access to the registry instead.

## Values to copy

| Where | Key | Example |
|---|---|---|
| config | `registries[].authRef` | `{authType: anonymous, allowDiscouragedAuth: {reason: local throwaway test registry}}` |
| config | `registries[].transport` | `{plainHTTP: {reason: local test registry without TLS}}` |

Complete example: [`examples/oci/valid/local-registry.yaml`](../../../examples/oci/valid/local-registry.yaml)
(`make registry-up run-local`).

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
| `authType "anonymous" is discouraged` (exit 40) | Missing exception | Add `allowDiscouragedAuth` with a reason |
| `http: server gave HTTP response to HTTPS client` | Plain-HTTP registry without `transport.plainHTTP` | Add the acknowledgement (loopback or anonymous only) |
| `permission denied by the registry` (exit 60 for the registry) | Wrong credentials, or the identity lacks `pull` on a repository | Check the credentials with `docker login` / `oras repo tags`; grant `pull` |
| `registry does not expose a repository catalog; set discovery.repositories` | `/v2/_catalog` is missing or restricted (it is not part of the OCI spec) | List the repositories in `registries[].discovery.repositories` |
| `x509: certificate signed by unknown authority` | Private CA | Set `registries[].transport.caFile` to the CA bundle (PEM) |
| `operation not supported by the registry` during apply | Deletes disabled (distribution: `storage.delete.enabled: false` → 405 `UNSUPPORTED`) | Enable deletes on the registry, or keep tidekeeper in plan mode |
