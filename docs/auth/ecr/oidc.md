# ECR — AssumeRoleWithWebIdentity (generic OIDC)

- Provider: `ecr` — authType: `oidc` — status: **supported**
- Facts and sources: [`docs/providers/ecr.md`](../../providers/ecr.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

For clusters and runners outside EKS. On EKS prefer
[`workload-identity`](workload-identity.md).

## Requirements

- An IAM OIDC identity provider for an OpenID Connect-compatible issuer (for example a non-EKS
  cluster's ServiceAccount issuer), and an IAM role whose trust policy allows
  `sts:AssumeRoleWithWebIdentity` from that provider.
- In tidekeeper's environment: `AWS_ROLE_ARN` (the role) and `AWS_WEB_IDENTITY_TOKEN_FILE`
  (a file with the OIDC token, for example a projected ServiceAccount token). tidekeeper uses
  the AWS SDK default credential chain, which reads both.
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
aws iam create-open-id-connect-provider --url https://oidc.example-cluster.example.com \
  --client-id-list sts.amazonaws.com
aws iam create-role --role-name tidekeeper --assume-role-policy-document file://trust.json
aws iam put-role-policy --role-name tidekeeper --policy-name tidekeeper-ecr \
  --policy-document file://tidekeeper-ecr.json
```

`trust.json` allows `sts:AssumeRoleWithWebIdentity` for the provider
`arn:aws:iam::123456789012:oidc-provider/oidc.example-cluster.example.com`, restricted to
tidekeeper's subject. Then set in the pod:

```sh
AWS_ROLE_ARN=arn:aws:iam::123456789012:role/tidekeeper
AWS_WEB_IDENTITY_TOKEN_FILE=/var/run/secrets/tidekeeper/aws-token
```

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].endpoint` | `123456789012.dkr.ecr.eu-west-1.amazonaws.com` |
| config | `registries[].authRef` | `{authType: oidc}` |
| pod environment | `AWS_ROLE_ARN` | `arn:aws:iam::123456789012:role/tidekeeper` |
| pod environment | `AWS_WEB_IDENTITY_TOKEN_FILE` | `/var/run/secrets/tidekeeper/aws-token` |

## Verify

```sh
tidekeeper-ecr preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| no credentials found by the SDK | `AWS_ROLE_ARN` or `AWS_WEB_IDENTITY_TOKEN_FILE` unset, or the token file missing | set both; mount the token |
| `AccessDenied` on `sts:AssumeRoleWithWebIdentity` | trust policy does not match the issuer, audience or subject | fix the trust policy |
| `InvalidIdentityToken` | the issuer is not reachable by AWS or the token expired | publish the issuer discovery document; refresh the projected token |
| `AccessDeniedException` on `DescribeRepositories` | policy scoped to a prefix, or missing action | list `discovery.repositories`, or widen the resource |
| `delete-permission` not verifiable | expected on ECR | with `preflight.requireVerifiedDeletePermission` this fails by design |
| first access-denied during `apply` stops the registry | no `ecr:BatchDeleteImage`, or a repository policy `Deny` | add the action; check repository policies |
