# ECR — IAM access keys

- Provider: `ecr` — authType: `static-token` — status: **discouraged, blocked unless exception**
- Facts and sources: [`docs/providers/ecr.md`](../../providers/ecr.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

Long-lived access keys are a standing secret. Prefer
[`workload-identity`](workload-identity.md) or [`oidc`](oidc.md).

## Requirements

- An IAM user with an access key pair: `secretRefs.accessKeyId` and
  `secretRefs.secretAccessKey`. Session tokens are not read.
- An explicit exception in the config: `authRef.allowDiscouragedAuth: {reason: …}`. Without it
  validation fails with `authType "static-token" is discouraged`.
- The region comes from the endpoint `<account>.dkr.ecr.<region>.amazonaws.com`. The catalog is
  available: `discovery.repositories` is optional.

## Minimum permissions

| Mode | IAM actions |
|---|---|
| plan (read-only) | `ecr:DescribeRepositories`, `ecr:DescribeImages`, `ecr:ListImages`, `ecr:BatchGetImage`, `ecr:GetLifecyclePolicy` |
| apply (delete/untag) | the above plus `ecr:BatchDeleteImage` |
| usage snapshots in the registry (`collect --publish`) | `ecr:GetAuthorizationToken` on `"Resource": "*"` |

The full policy is in [`workload-identity`](workload-identity.md#steps) and
[`docs/providers/ecr.md`](../../providers/ecr.md) §8. Whether `DescribeRepositories` needs
`"Resource": "*"` for discovery is **UNVERIFIED**.

`preflight` always reports the delete permission as "not verifiable": `BatchDeleteImage` has no
dry run.

## Steps

Fictitious values; `tidekeeper-ecr.json` is the policy above:

```sh
aws iam create-user --user-name tidekeeper
aws iam put-user-policy --user-name tidekeeper --policy-name tidekeeper-ecr \
  --policy-document file://tidekeeper-ecr.json
aws iam create-access-key --user-name tidekeeper
kubectl -n tidekeeper create secret generic tidekeeper-ecr \
  --from-literal=accessKeyId='<access-key-id>' --from-literal=secretAccessKey='<secret-access-key>'
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].endpoint` | `123456789012.dkr.ecr.eu-west-1.amazonaws.com` |
| config | `registries[].authRef` | `{authType: static-token, secretRefs: {accessKeyId: {env: AWS_ACCESS_KEY_ID}, secretAccessKey: {env: AWS_SECRET_ACCESS_KEY}}, allowDiscouragedAuth: {reason: "CI runner outside AWS without OIDC"}}` |
| Kubernetes Secret | `accessKeyId`, `secretAccessKey` | the access key pair |

## Verify

```sh
tidekeeper-ecr preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| `authType "static-token" is discouraged for ecr` | no exception | use a federated authType, or set `allowDiscouragedAuth` with a reason |
| `UnrecognizedClientException` / `InvalidSignatureException` | wrong, deactivated or deleted key | create a new access key |
| `AccessDeniedException` on `DescribeRepositories` | policy scoped to a prefix, or missing action | list `discovery.repositories`, or widen the resource |
| `delete-permission` not verifiable | expected on ECR | with `preflight.requireVerifiedDeletePermission` this fails by design |
| first access-denied during `apply` stops the registry | no `ecr:BatchDeleteImage`, or a repository policy `Deny` | add the action; check repository policies |
