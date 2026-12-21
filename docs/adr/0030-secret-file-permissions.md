# 0030. Permissions of secret files (validation phase 4)

- Status: accepted
- Date: 2026-12-17
- Deciders: implementer (spec 5.9 phase 4)

## Decision

Warn when a referenced secret file is group- or world-readable or writable; fail only with
`strictSecretFilePermissions: true`. Kubernetes Secret volumes default to mode 0644, so
rejecting would break common setups; the chart mounts secrets with `defaultMode: 0400` and the
pod's `fsGroup`, which passes the strict check.
