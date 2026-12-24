# Harbor / OVHcloud — OIDC user CLI secret

- Provider: `harbor` (or `ovh`) — authType: `oidc-cli-secret` — status: **supported**
- Facts and sources: [`docs/providers/harbor.md`](../../providers/harbor.md), section 8.
- Adapter tested against Harbor v2.16.0 (F9a, 2026-12-23) with robot accounts; the CLI secret
  path is not separately tested. The `init` wizard and the setup skill render this same content.

## Requirements

- Harbor in OIDC authentication mode. Each OIDC user has a CLI secret that Harbor accepts as the
  password for API and registry calls.
- The secret belongs to a person: if that person leaves or regenerates it, tidekeeper stops
  working. Prefer a [project robot account](robot-account.md) for unattended runs.

## Minimum permissions

| Mode | Role of the OIDC user |
|---|---|
| plan (read-only) | project member with at least the Guest role |
| apply (delete/untag) | a role that may delete artifacts and tags (Maintainer or Project Admin; **UNVERIFIED**: check Harbor's role matrix) |

`preflight` reads the user's own permissions (`/users/current/permissions`) and fails without
`artifact:delete`.

## Steps

Harbor UI, logged in as the OIDC user: **user menu → User Profile → CLI secret**, copy it (or
generate a new one; the old one stops working).

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: oidc-cli-secret, params: {username: jane.doe}, secretRefs: {password: {env: HARBOR_CLI_SECRET}}}` |
| Kubernetes Secret | `password` | the CLI secret |

## Verify

```sh
tidekeeper-harbor preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `401 UNAUTHORIZED` | the CLI secret was regenerated, or the user's OIDC session expired | copy the current CLI secret |
| `delete-permission` fails in `preflight` | the user's project role cannot delete | change the role, or use a robot account |
