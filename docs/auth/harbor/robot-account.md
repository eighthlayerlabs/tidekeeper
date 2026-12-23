# Harbor / OVHcloud — Project robot account

- Provider: `harbor` (or `ovh`) — authType: `robot-account` — status: **preferred**
- Facts and sources: [`docs/providers/harbor.md`](../../providers/harbor.md), sections 8 and 11.
- Permissions below verified against Harbor v2.16.0 (2026-12-23, `make test-harbor`). The
  `init` wizard and the setup skill render this same content.

## Requirements

- A Harbor project per set of repositories, and a project admin (or a system admin) to create
  the robot account. One robot per project; a system robot account can cover several projects.
- Robot accounts expire after 30 days unless created with "Never Expired" or a longer duration:
  plan the rotation, an expired robot gets `401`.

## Minimum permissions

| Mode | Robot permissions |
|---|---|
| plan (read-only) | `repository: list, pull`, `artifact: list, read`, `tag: list` |
| apply (delete/untag) | the above plus `artifact: delete`, `tag: delete` |
| usage snapshots in the registry (`collect --publish`) | `repository: push` on the snapshot repository's project |

`preflight` reads the robot's own permissions (`/users/current/permissions`): it fails when
`artifact:delete` is missing and says so when `tag:delete` is missing (untag would fail).

## Steps

Harbor UI: **Projects → (project) → Robot Accounts → New Robot Account**, choose the permissions
above, copy the secret (shown once). Or with the API, as a project admin (fictitious values):

```sh
curl -u 'admin-user:…' -H 'Content-Type: application/json' -X POST https://harbor.example.com/api/v2.0/robots -d '{
  "name": "tidekeeper", "level": "project", "duration": 90,
  "permissions": [{"kind": "project", "namespace": "team-a", "access": [
    {"resource": "repository", "action": "list"}, {"resource": "repository", "action": "pull"},
    {"resource": "artifact", "action": "list"},   {"resource": "artifact", "action": "read"},
    {"resource": "tag", "action": "list"},
    {"resource": "artifact", "action": "delete"}, {"resource": "tag", "action": "delete"}]}]}'
```

The answer has `name` (`robot$team-a+tidekeeper`) and `secret`.

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | `{authType: robot-account, params: {username: "robot$team-a+tidekeeper"}, secretRefs: {password: {env: REGISTRY_PASSWORD}}}` |
| Kubernetes Secret | `password` | the robot secret |

## Verify

```sh
tidekeeper-harbor preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `401 UNAUTHORIZED` | wrong secret, or the robot expired | refresh the secret or create a new robot |
| `403 FORBIDDEN` listing a project | the robot has no grant on that private project | set `discovery.repositories`, or add the project to the robot |
| `delete-permission` fails in `preflight` | no `artifact:delete` | add Delete Artifact to the robot |
| `412 … configured as immutable` | an immutability rule covers a tag | expected: tidekeeper protects immutable artifacts; the rule wins |
| `412 … referenced by others` | the artifact is a child of an index | delete the index instead |
