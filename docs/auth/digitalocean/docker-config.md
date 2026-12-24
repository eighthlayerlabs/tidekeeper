# DigitalOcean — Registry docker credentials

- Provider: `digitalocean` — authType: `docker-config` — status: **supported**
- Facts and sources: [`docs/providers/digitalocean.md`](../../providers/digitalocean.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

Prefer [`static-token`](static-token.md): the research rates these credentials as broader than
needed. They are read-only by default, **non-expiring by default**, and apply to **every
registry** in the account.

## Requirements

- `doctl` authenticated against the account, to generate the docker config file. The file
  "contains a DigitalOcean API token": tidekeeper reads the password for
  `registry.digitalocean.com` from it and uses it as an API token.
- Endpoint `registry.digitalocean.com`; repositories are `<registry>/<repository>`. The catalog
  is available, so `discovery.repositories` is optional.

## Minimum permissions

| Mode | Credentials |
|---|---|
| plan (read-only) | `doctl registries docker-config` (read-only, the default) |
| apply (delete/untag) | **UNVERIFIED**: whether any docker-config credential (even `--read-write`) can delete is not documented |

Generating the credentials needs `registry:read` on the token `doctl` uses, plus
`registry:update` for `--read-write`. `preflight` cannot read the embedded token's scopes:
"not verifiable" if it can read the registry, denied otherwise.

## Steps

Generate the file with an expiry, and store it in a Kubernetes Secret (fictitious names):

```sh
doctl registries docker-config --expiry-seconds 2592000 > docker-config.json
kubectl -n tidekeeper create secret generic tidekeeper-do --from-file=config=docker-config.json
rm docker-config.json
```

Add `--read-write` only if a later validation shows it is needed for deletes.

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].endpoint` | `registry.digitalocean.com` |
| config | `registries[].authRef` | `{authType: docker-config, secretRefs: {config: {file: /var/run/secrets/tidekeeper/config}}}` |
| Kubernetes Secret | `config` | the file written by `doctl registries docker-config` |

`secretRefs.config` can also be an environment variable holding the JSON:
`{config: {env: DOCKER_CONFIG_JSON}}`.

## Verify

```sh
tidekeeper-do preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `no DigitalOcean API token in the credentials` | the file has no password for `registry.digitalocean.com` | regenerate it with `doctl registries docker-config` |
| `401` | credentials expired (`--expiry-seconds`) or revoked | regenerate the file |
| `delete-permission` denied: `the token cannot read the registry (registry:read)` | the embedded token cannot read | regenerate the file |
| `delete-permission` not verifiable | expected: scopes are not exposed | with `preflight.requireVerifiedDeletePermission` this fails by design |
| first `401`/`403` during `apply` stops the registry | the credentials cannot delete | use [`static-token`](static-token.md) with `registry:delete` |
