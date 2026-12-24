# Harbor / OVHcloud — Local user or generated admin

- Provider: `harbor` (or `ovh`) — authType: `basic` — status: **discouraged, blocked unless exception**
- Facts and sources: [`docs/providers/harbor.md`](../../providers/harbor.md), sections 8 and 11.
- Adapter tested against Harbor v2.16.0 (F9a, 2026-12-23); OVHcloud remains experimental. The
  `init` wizard and the setup skill render this same content.

## Requirements

- A Harbor local (database) user, or the admin account OVHcloud generates for a Managed Private
  Registry. These accounts are over-privileged and tied to people: prefer a
  [project robot account](robot-account.md).
- An explicit exception in the configuration, `authRef.allowDiscouragedAuth.reason`; without it,
  validation blocks this type.

## Minimum permissions

| Mode | Role |
|---|---|
| plan (read-only) | project member with at least the Guest role (lists repositories, artifacts and tags) |
| apply (delete/untag) | a project role that may delete artifacts and tags (Maintainer or Project Admin; **UNVERIFIED**: check Harbor's role matrix) |

`preflight` reads the user's own permissions for the repository's project
(`/users/current/permissions`) and fails without `artifact:delete`.

## Steps

Harbor UI: **Administration → Users** (local database auth mode) to create the user, then
**Projects → (project) → Members** to add it with the role above. On OVHcloud, the generated
admin is shown when the registry is created; create a robot account with it instead of using it.

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: basic, params: {username: tidekeeper-svc}, secretRefs: {password: {env: HARBOR_PASSWORD}}, allowDiscouragedAuth: {reason: "robot accounts disabled by our Harbor policy"}}` |
| Kubernetes Secret | `password` | the user's password |

## Verify

```sh
tidekeeper-harbor preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| validation: `authType "basic" is discouraged` | no exception recorded | use a robot account, or set `allowDiscouragedAuth` with a reason |
| `401 UNAUTHORIZED` | wrong password, or the user is disabled | check the user in Harbor |
| `delete-permission` fails in `preflight` | the role cannot delete artifacts | give a Maintainer role on the project |
