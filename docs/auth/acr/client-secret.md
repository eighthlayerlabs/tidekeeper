# ACR — Service principal with client secret

- Provider: `acr` — authType: `client-secret` — status: **supported (not recommended in-cluster)**
- Facts and sources: [`docs/providers/acr.md`](../../providers/acr.md), section 8.
- Skeleton created in F0 (2026-12-17); completed when the adapter is implemented (F5/F9) and
  reviewed in F12. The `init` wizard and the setup skill render this same content.

## Requirements

TODO

## Minimum permissions

| Mode | Role / policy / scopes |
|---|---|
| plan (read-only) | TODO |
| apply (delete/untag) | TODO |

## Steps

TODO — commands to create the identity and grant permissions (read-only examples with fictitious values).

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].authRef` | TODO |
| chart values | TODO | TODO |

## Verify

```sh
tidekeeper-acr preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| TODO | | |
