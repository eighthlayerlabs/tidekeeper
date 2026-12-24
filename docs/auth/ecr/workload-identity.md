# ECR — IRSA or EKS Pod Identity

- Provider: `ecr` — authType: `workload-identity` — status: **preferred**
- Facts and sources: [`docs/providers/ecr.md`](../../providers/ecr.md), sections 7 and 8.
- Adapter implemented in F9b (2026-12-24); **experimental**: not yet validated against the real
  service. The `init` wizard and the setup skill render this same content.

## Requirements

- An EKS cluster and an IAM role for tidekeeper, bound to its Kubernetes ServiceAccount with
  either:
  - **EKS Pod Identity** (preferred on EKS): a Pod Identity association on the EKS side; no
    ServiceAccount annotation; or
  - **IRSA**: the ServiceAccount annotated `eks.amazonaws.com/role-arn`. A regional STS
    endpoint is recommended.
- tidekeeper uses the AWS SDK default credential chain, which reads what EKS injects. The region
  comes from the endpoint `<account>.dkr.ecr.<region>.amazonaws.com`.
- The catalog is available: `discovery.repositories` is optional.

## Minimum permissions

| Mode | IAM actions |
|---|---|
| plan (read-only) | `ecr:DescribeRepositories`, `ecr:DescribeImages`, `ecr:ListImages`, `ecr:BatchGetImage`, `ecr:GetLifecyclePolicy` |
| apply (delete/untag) | the above plus `ecr:BatchDeleteImage` |
| usage snapshots in the registry (`collect --publish`) | `ecr:GetAuthorizationToken` on `"Resource": "*"` |

Resource ARN format: `arn:aws:ecr:<region>:<account>:repository/<name>`. Whether
`DescribeRepositories` across all repositories needs `"Resource": "*"` for discovery (instead
of a prefix ARN) is **UNVERIFIED**: if discovery fails with a prefix, list the repositories.

`preflight` always reports the delete permission as "not verifiable": `BatchDeleteImage` has no
dry run. During `apply`, the first access-denied error stops deletions for the registry.

## Steps

Policy (fictitious account `123456789012`, region `eu-west-1`, prefix `team-a/`), saved as
`tidekeeper-ecr.json`:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "TidekeeperRead",
      "Effect": "Allow",
      "Action": [
        "ecr:DescribeRepositories",
        "ecr:DescribeImages",
        "ecr:ListImages",
        "ecr:BatchGetImage",
        "ecr:GetLifecyclePolicy",
        "ecr:BatchDeleteImage"
      ],
      "Resource": "arn:aws:ecr:eu-west-1:123456789012:repository/team-a/*"
    }
  ]
}
```

Drop `ecr:BatchDeleteImage` for a plan-only role. Attach it to the role and bind the role:

```sh
aws iam put-role-policy --role-name tidekeeper --policy-name tidekeeper-ecr \
  --policy-document file://tidekeeper-ecr.json
# EKS Pod Identity
aws eks create-pod-identity-association --cluster-name example-cluster \
  --namespace tidekeeper --service-account tidekeeper \
  --role-arn arn:aws:iam::123456789012:role/tidekeeper
# or IRSA
kubectl -n tidekeeper annotate serviceaccount tidekeeper \
  eks.amazonaws.com/role-arn=arn:aws:iam::123456789012:role/tidekeeper
```

The role's trust policy must allow the chosen mechanism (Pod Identity or the cluster's OIDC
provider for IRSA).

## Values to copy

| Where | Key | Example (fictitious) |
|---|---|---|
| config | `registries[].endpoint` | `123456789012.dkr.ecr.eu-west-1.amazonaws.com` |
| config | `registries[].authRef` | `{authType: workload-identity}` |
| ServiceAccount (IRSA only) | annotation `eks.amazonaws.com/role-arn` | `arn:aws:iam::123456789012:role/tidekeeper` |

## Verify

```sh
tidekeeper-ecr preflight --config config.yaml --registry <name>
```

## Typical errors

| Symptom | Cause | Fix |
|---|---|---|
| no credentials found by the SDK | no Pod Identity association, or ServiceAccount not annotated (IRSA) | create the association or the annotation; restart the pod |
| `AccessDenied` on `sts:AssumeRoleWithWebIdentity` (IRSA) | the role's trust policy does not match the cluster OIDC provider or ServiceAccount | fix the trust policy |
| `AccessDeniedException` on `DescribeRepositories` | policy scoped to a prefix, or missing action | list `discovery.repositories`, or widen the resource |
| `delete-permission` not verifiable | expected on ECR | with `preflight.requireVerifiedDeletePermission` this fails by design |
| first access-denied during `apply` stops the registry | no `ecr:BatchDeleteImage`, or a repository policy `Deny` | add the action; check repository policies |
| endpoint is not an ECR private registry | wrong host | use `<account>.dkr.ecr.<region>.amazonaws.com` |
