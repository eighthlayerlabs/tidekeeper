---
name: tidekeeper-auth
description: Help choose and set up how tidekeeper authenticates to a container registry (ACR, ECR, GAR, GHCR, Docker Hub, DigitalOcean, Harbor/OVH, generic OCI) with the least privilege, without ever handling the secret itself. Use when the user asks which credentials tidekeeper needs, how to create them, or why preflight reports a permission problem.
---

# Set up tidekeeper's authentication

The facts live in `docs/auth/README.md` (one row per provider and authType, with its status)
and in `docs/auth/<provider>/<authType>.md`. Each guide covers requirements, minimum permissions,
steps, values to copy, verification and typical errors. Read the guide; do not answer from
memory.

## Questions

1. Which provider and where tidekeeper will run: in Kubernetes on that cloud, in another
   cluster, or on a workstation or VM. Workload identity is only available in the first case.
2. Read only (`plan`) or also deleting (`apply`)? Grant the read-only set first. Add delete
   permissions when the user is ready to apply.
3. Offer the **preferred** type first and explain why: no long-lived secret, or the narrowest
   scope. **Supported** types are fine with a reason. **Discouraged** types are blocked by
   tidekeeper unless the configuration records `allowDiscouragedAuth` with a reason. Ask the user
   for that reason; never invent it.

## Output

- The `auth` block of a `tidekeeper-init` answer file (`docs/guides/init.md`): `type`, `params`,
  and `secrets` as `env:NAME` or `file:/path`.
- The steps from the guide, adapted to the user's names. Use fictitious placeholders where the
  user has not given real values.
- How to verify: `<binary> preflight --config tidekeeper.yaml --registry <name>`. Then explain
  its delete-permission result. Several providers can only answer "not verifiable": ECR,
  DigitalOcean, Docker Hub, and GHCR with the right scopes.

Never ask for, repeat, store or put a token, password or key in a file or command line. If the
user pastes one, tell them to revoke it.
