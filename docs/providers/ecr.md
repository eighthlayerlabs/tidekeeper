# Amazon Elastic Container Registry (ECR, private)

> Research status: partial. Consulted: 2026-12-17.
> Every factual statement links to official documentation. Statements that could not be
> confirmed from an official source are marked **UNVERIFIED** and must not drive
> implementation until confirmed.

All sources were consulted on 2026-12-17. Numbers in brackets refer to the Sources list.

## Summary

| Topic | Answer | Source |
|---|---|---|
| Recommended client approach | `aws-sdk-go-v2` `config` + `service/ecr` (SigV4, credential chain, retries). No Distribution API needed. | [33] [34] [35] |
| Delete granularity | `BatchDeleteImage` by digest (image + all tags) or by tag (removes the tag). **Removing the last tag deletes the image.** Up to 100 ids per call. | [6] [14] |
| Space reclaimed | **UNVERIFIED** (not documented in the pages consulted) | — |
| Last pull date exposed | **Yes**: `ImageDetail.lastRecordedPullTime`, refreshed "at least once every 24 hours" | [2] |
| Delete permission verifiable without side effects (D13) | **Partial**: `iam:SimulatePrincipalPolicy`. It evaluates identity policies and SCPs; resource policies only if supplied and only for IAM users. | [27] [28] |
| Native soft delete / restore | **No soft delete** found. **Archive** storage class (reversible, restore within ~20 min, 90-day minimum storage, archived images not pullable) is the closest alternative. | [16] [17] [10] |
| Preferred auth type | `workload-identity`: EKS Pod Identity or IRSA | [31] [30] |

## 1. Go SDK and no-SDK alternative

- **SDK:** `github.com/aws/aws-sdk-go-v2/config` v1.34.2 and
  `github.com/aws/aws-sdk-go-v2/service/ecr` v1.72.2. Both are v1 (GA), and both are shown as
  published Dec 17, 2026 on pkg.go.dev [34] [35].
- **Measured by the project on 2026-12-17:** 9.3 MB, 15 modules (linux/amd64, static, `-s -w`).
- **What the SDK is used for:**
  - Listing: `DescribeRepositories`, `DescribeImages`, `ListImages`.
  - Manifest retrieval for the recovery record: `BatchGetImage`, the call used on every pull to
    retrieve the manifest [12].
  - Deletion: `BatchDeleteImage`.
  - Optional D13 check: IAM `SimulatePrincipalPolicy`. This adds `service/iam`; its module count
    has not been measured (**UNVERIFIED**).
- **No-SDK alternative:** the ECR API is JSON over HTTPS with `X-Amz-Target` headers and AWS
  Signature Version 4 [6].
  - Doing without the SDK means hand-rolling SigV4, plus web-identity/IRSA, Pod Identity and STS
    credential providers with refresh.
  - AWS: "Unless you have a good reason not to, we recommend that you always use an SDK or the
    CLI" [33].
  - The registry endpoint (`/v2/...`) still needs an authorization token from the SigV4-signed
    `GetAuthorizationToken` [9] [20], so it does not remove the SDK.
- **Recommendation:** SDK `config` + `service/ecr`.
  - Request signing and identity flows are security-sensitive.
  - The SDK also retries `ThrottlingException` automatically [11].
  - The extra ~0.8 MB over ACR is justified.

## 2. Naming and structure

- **Registry:** one default private registry per account and region. URL:
  `https://<aws_account_id>.dkr.ecr.<region>.amazonaws.com` [22].
- **`registryId`:** the 12-digit account ID, `[0-9]{12}` [1].
- **Repository name:** 2–256 characters, matching
  `[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(\/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*` [1].
- **Endpoint formats** for China / GovCloud / dual-stack are **UNVERIFIED**.
- **tidekeeper declaration** (fictitious values):

  ```yaml
  provider: ecr
  registry: 123456789012.dkr.ecr.eu-west-1.amazonaws.com
  # validate: ^([0-9]{12})\.dkr\.ecr\.([a-z0-9-]+)\.amazonaws\.com$  -> registryId, region
  repositories:
    - team-a/api        # must match the ECR repository name pattern above
  ```

## 3. Listing

- **Repositories:** `DescribeRepositories` uses `maxResults` (1–1000, default up to 100) and
  `nextToken` [5].
- **Images:** `DescribeImages` uses `maxResults` (1–1000, default 100) and `nextToken`, with
  `filter.tagStatus` = `TAGGED | UNTAGGED | ANY` [1] [3].
  - **Pitfall:** `filter.imageStatus` = `ACTIVE | ARCHIVED | ACTIVATING | ANY`, and "if not
    specified, only images with ACTIVE status are returned" [3]. tidekeeper must pass `ANY`, or
    at least be aware that archived images are hidden.
- **`ImageDetail` fields** [2]:
  - `imageDigest`, `imageTags` (array), `imagePushedAt`.
  - `lastRecordedPullTime`: refreshed at least once every 24 h, so it is precise only for images
    pulled at most once a day.
  - `imageSizeInBytes`: compressed. For a manifest list it is "the max size of all manifests in
    the list".
  - `imageManifestMediaType`, `artifactMediaType`, `subjectManifestDigest` (set for referrers),
    `imageStatus`, `lastArchivedAt`, `lastActivatedAt`.
- **`ListImages`:** returns digest/tag pairs only; same pagination and filters [4].
- **Untagged manifests** are visible with `tagStatus=UNTAGGED` [3] [4].
- **Multi-arch indexes:** children referenced by an index cannot be deleted or expired while the
  index exists. See §4 and §6.

## 4. Deletion

- **`BatchDeleteImage`** [6]:
  - "You can remove a tag from an image by specifying the image's tag … **When you remove the
    last tag from an image, the image is deleted** … You can completely delete an image (and all
    of its tags) by specifying the image's digest."
  - Up to 100 `imageIds` per call. The user guide states the same rules [14].
- **Untag:** supported only while other tags remain. Removing the last tag = deleting the image.
  - Decisions to "untag" a digest whose remaining tags would all be removed must be treated as
    **delete** (rules, safeguards and the recovery record apply).
  - The call is not conditional; another client could remove a sibling tag concurrently. Re-check
    tags immediately before the call and accept the residual race.
- **Index children:** `ImageFailure.failureCode` includes `ImageReferencedByManifestList` [7].
  - ORAS deletion of a pre-OCI-1.1 child fails with "Requested image referenced by manifest list"
    until the index is deleted [15].
  - Order deletions: index first, then children.
- **Referrers:**
  - Lifecycle policies automatically expire referrers within 24 h of the subject's deletion [18].
  - Whether a direct `BatchDeleteImage` of a subject cascades to referrers is **UNVERIFIED**.
- **OCI Distribution `DELETE /v2/<name>/manifests/<digest>`:**
  - ECR documents deleting artifacts with `oras manifest delete` against the registry endpoint
    [15], which implies support.
  - A formal ECR reference for the Distribution DELETE endpoint is **UNVERIFIED**.
  - tidekeeper should use `BatchDeleteImage` anyway.
- **Space reclaim** (immediate vs deferred, billing stop) is **UNVERIFIED**.
- **Immutability:**
  - Repository setting `imageTagMutability` = `MUTABLE | IMMUTABLE | IMMUTABLE_WITH_EXCLUSION |
    MUTABLE_WITH_EXCLUSION`, with up to 5 exclusion filters [8].
  - Documented effect: pushing an existing tag fails with `ImageTagAlreadyExistsException` [13].
  - Whether immutability blocks `BatchDeleteImage` by tag or digest is **UNVERIFIED** (not stated in
    [13]).
- **Idempotency:**
  - `BatchDeleteImage` returns HTTP 200 with per-item `failures[]`. `failureCode=ImageNotFound`
    maps to `noop-404` [6] [7].
  - A missing repository raises `RepositoryNotFoundException` (HTTP 400) [6].
- **Archived images** can still be deleted with `BatchDeleteImage`, but are charged for the 90-day
  minimum [17].
- **Replication:**
  - Deletions are **not** replicated by default.
  - With "replication of deletes" enabled, tag removals and deletions (including the "last tag
    removed ⇒ image deleted" case) propagate to every destination [21].
  - `plan` should warn when this is enabled.

## 5. Rate limits and errors

- **Documented per-region quotas** (adjustable) [12]:

  | API | Requests per second |
  |---|---|
  | `BatchGetImage` | 2,000 |
  | `GetAuthorizationToken` | 500 |
  | `GetDownloadUrlForLayer` | 3,000 |
  | `PutImage` | 10 |

  - Images per repository: 100,000. Repositories per region: 100,000. Tags per image: 1,000.
  - Quotas for `DescribeImages`, `ListImages`, `DescribeRepositories` and `BatchDeleteImage` are
    **not listed** in [12] (**UNVERIFIED**).
- **Throttling:** `ThrottlingException`, HTTP 400, "The AWS SDKs automatically retry requests that
  receive this exception" [11]. HTTP 429 / `Retry-After` semantics for the API are **UNVERIFIED**.
- **Other errors:**
  - `InvalidParameterException` (400) [6].
  - `ServerException` (500) [6].
  - `ServiceUnavailable` (503) [11].
  - Per-item failure codes: `InvalidImageDigest`, `InvalidImageTag`, `ImageTagDoesNotMatchDigest`,
    `ImageNotFound`, `MissingDigestAndTag`, `ImageReferencedByManifestList`, `KmsError`, … [7].

## 6. Native lifecycle / retention policies

- **Lifecycle policies** [18] [19]:
  - Rules select by tag status/prefix and `countType`: `imageCountMoreThan`, `sinceImagePushed`,
    `sinceImagePulled`, `sinceImageTransitioned`.
  - Actions are expire or transition to archive. Actions happen "within 24 hours" of meeting the
    criteria, and a preview is available.
  - Images referenced by a manifest list cannot be expired or archived until the list is.
  - Referrers are expired within 24 h of subject deletion.
  - Quota: 50 rules per policy [12].
- **Archive** [16] [17]:
  - Moves images to a low-cost class, manually (`UpdateImageStorageClass`, `targetStorageClass` =
    `STANDARD | ARCHIVE` [10]) or through lifecycle rules.
  - Archived images return 404 on pull.
- **Pull-through cache** repositories can carry lifecycle policies through repository creation
  templates. Tag immutability prevents cache updates [36]. tidekeeper should list such
  repositories explicitly. Interaction is **UNVERIFIED**.
- **Coexistence:** a lifecycle policy and tidekeeper on the same repository means double
  management. A lifecycle expiry can delete an image that tidekeeper's `protectInUse` would have
  kept.
  - Recommendation: `plan` reads `GetLifecyclePolicy` (IAM action listed in [25]) and warns.
  - Recommended pattern: either let tidekeeper own deletion, or restrict lifecycle rules to
    archive-only.

## 7. Delete permission verification (D13)

Result: **partial** (warn, unless strict mode).

- **`BatchDeleteImage` has no dry-run parameter** in its request syntax [6].
- **`iam:SimulatePrincipalPolicy`** [27]:
  - It "does not perform the API operations; it only checks the authorization".
  - Required permission: the IAM action `iam:SimulatePrincipalPolicy` (access level Read) [29].
- **Inputs:**
  - `PolicySourceArn` must be an IAM **user, group or role** [27].
  - With IRSA / Pod Identity the caller is an assumed-role session. The role ARN must be derived,
    for example from `sts:GetCallerIdentity`; that derivation is **UNVERIFIED**.
  - `ActionNames=["ecr:BatchDeleteImage"]` and
    `ResourceArns=["arn:aws:ecr:eu-west-1:123456789012:repository/team-a/api"]`.
- **Limitations** [27] [28]:
  - Evaluates identity-based policies and SCPs.
  - Resource-based policies (ECR repository policies) are only evaluated if supplied, and "for IAM
    users only". So an explicit `Deny` in a repository policy is missed for role-based identities.
  - RCPs are not supported.
  - Results "can differ" (VPC endpoint policies, role chaining…).
  - It discloses permissions information.
- **Recommendation:**
  - Run the simulation when the extra `iam:SimulatePrincipalPolicy` grant on the role's own ARN is
    present.
  - Report "not verifiable" otherwise.
  - Rely on the "first 403 stops the registry" rule (`AccessDeniedException`; exact code for ECR
    **UNVERIFIED**).

## 8. Authentication

| tidekeeper `authType` | Mechanism | Status | Notes |
|---|---|---|---|
| `workload-identity` (EKS Pod Identity) | Pod Identity association maps an IAM role to a ServiceAccount; EKS sets env vars that the SDK default chain reads | **Preferred on EKS** | No ServiceAccount annotation. The association is created on the EKS side [31]. |
| `workload-identity` (IRSA) | ServiceAccount annotated `eks.amazonaws.com/role-arn: arn:aws:iam::123456789012:role/tidekeeper` | Supported | Regional STS endpoint recommended [30]. |
| `oidc` | `AssumeRoleWithWebIdentity` with any OpenID Connect-compatible IdP (e.g. a non-EKS cluster's SA issuer) | Supported | [32] |
| `static-token` (IAM access keys) | Long-lived access key ID + secret | **Discouraged / blocked unless exception** | Rationale: long-lived secret. AWS-specific guidance not consulted (**UNVERIFIED**). |

- **Registry tokens** (only needed if tidekeeper talks to `/v2` directly):
  - `GetAuthorizationToken` returns a regional token valid **12 hours** [9] [20].
  - A global bearer token is available via `signin:CreateBearerToken` (default 12 h, as short as
    5 min) [20].
  - Tokens do not grant extra permissions [20].
- **Minimum IAM policy — plan (read-only)**, built from [23] [24] [25]:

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
        "ecr:GetLifecyclePolicy"
      ],
      "Resource": "arn:aws:ecr:eu-west-1:123456789012:repository/team-a/*"
    }
  ]
}
```

- **Apply:** add `"ecr:BatchDeleteImage"` to the same statement.
- **Optional additions:**
  - `ecr:GetAuthorizationToken` on `"Resource": "*"`, only if the `/v2` endpoint is used. The ECR
    examples always scope it to `*` [23] [24].
  - For D13, a statement allowing `iam:SimulatePrincipalPolicy` on
    `arn:aws:iam::123456789012:role/tidekeeper`.
- Resource ARN format: `arn:${Partition}:ecr:${Region}:${Account}:repository/${RepositoryName}`
  [25].
- Whether `DescribeRepositories` across all repositories needs `Resource: "*"` (versus a prefix
  ARN) for discovery is **UNVERIFIED**.

## 9. Soft delete and recovery

- **No native soft delete or undelete** was found in the API reference or user guide pages
  consulted. Deletion through `BatchDeleteImage` is final (absence of a feature;
  **UNVERIFIED** as a positive statement).
- **Archive as a reversible alternative** [16] [17] [10]:
  - Restore through `UpdateImageStorageClass` to `STANDARD`, completed within ~20 minutes.
  - Restored images behave like newly pushed ones.
  - 90-day minimum storage charge.
  - Candidate for a future tidekeeper action `archive` instead of `delete`; it is not part of v1
    scope.
- **Recovery from tidekeeper's recovery record:**
  - Re-push the original manifest with `PutImage` (creates or updates the manifest and tags [12]).
    This only works if all referenced layers still exist; layer retention after deletion is
    **UNVERIFIED**.
  - Otherwise rebuild and push.
  - If replication of deletes is enabled, destinations are also affected [21].

## 10. Open questions

| Item | How to confirm |
|---|---|
| When is storage reclaimed and billing stopped after `BatchDeleteImage`? Are unique layers deleted immediately? | AWS ECR pricing/FAQ docs, or support. |
| Does tag immutability block `BatchDeleteImage` by tag or digest? | Sandbox test, or ECR docs. |
| Does deleting a subject via `BatchDeleteImage` cascade to referrers? | Sandbox test. |
| Formal ECR documentation of the OCI Distribution DELETE manifest endpoint | ECR user guide / OCI conformance statement. |
| API rate quotas for `DescribeImages` / `ListImages` / `BatchDeleteImage` | Service Quotas console for ECR, or AWS docs. |
| Exact error code for an unauthorized `BatchDeleteImage` (`AccessDeniedException`?) | ECR CommonErrors / sandbox test. |
| Deriving the role ARN from an assumed-role session for `SimulatePrincipalPolicy` | IAM docs on `GetCallerIdentity` and role session ARNs. |
| Module count when adding `service/iam` | Measure in a throwaway module. |
| Endpoint formats for aws-cn / aws-us-gov / dual-stack | ECR endpoints docs. |

## Sources

1. ECR API: DescribeImages — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_DescribeImages.html> (consulted 2026-12-17)
2. ECR API: ImageDetail — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_ImageDetail.html> (consulted 2026-12-17)
3. ECR API: DescribeImagesFilter — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_DescribeImagesFilter.html> (consulted 2026-12-17)
4. ECR API: ListImages — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_ListImages.html> (consulted 2026-12-17)
5. ECR API: DescribeRepositories — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_DescribeRepositories.html> (consulted 2026-12-17)
6. ECR API: BatchDeleteImage — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_BatchDeleteImage.html> (consulted 2026-12-17)
7. ECR API: ImageFailure — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_ImageFailure.html> (consulted 2026-12-17)
8. ECR API: PutImageTagMutability — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_PutImageTagMutability.html> (consulted 2026-12-17)
9. ECR API: GetAuthorizationToken — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_GetAuthorizationToken.html> (consulted 2026-12-17)
10. ECR API: UpdateImageStorageClass — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_UpdateImageStorageClass.html> (consulted 2026-12-17)
11. ECR API: Common error types — <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/CommonErrors.html> (consulted 2026-12-17)
12. ECR service quotas — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/service-quotas.html> (consulted 2026-12-17)
13. Preventing image tags from being overwritten — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-tag-mutability.html> (consulted 2026-12-17)
14. Deleting an image in Amazon ECR — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/delete_image.html> (consulted 2026-12-17)
15. Deleting signatures and other artifacts — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-artifact-delete.html> (consulted 2026-12-17)
16. Archiving an image (archival storage class) — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/archive_restore_image.html> (consulted 2026-12-17)
17. Archiving an image (procedure and constraints) — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/archive-image.html> (consulted 2026-12-17)
18. Lifecycle policies — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/LifecyclePolicies.html> (consulted 2026-12-17)
19. Lifecycle policy parameters — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/lifecycle_policy_parameters.html> (consulted 2026-12-17)
20. Private registry authentication — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/registry_auth.html> (consulted 2026-12-17)
21. Replicating image deletions — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/replication-delete.html> (consulted 2026-12-17)
22. Private registry concepts — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/Registries.html> (consulted 2026-12-17)
23. ECR identity-based policy examples — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/security_iam_id-based-policy-examples.html> (consulted 2026-12-17)
24. IAM permissions for pushing an image — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-push-iam.html> (consulted 2026-12-17)
25. Service Authorization Reference: Amazon ECR — <https://docs.aws.amazon.com/service-authorization/latest/reference/list_amazonelasticcontainerregistry.html> (consulted 2026-12-17)
26. AWS managed policies for ECR — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/security-iam-awsmanpol.html> (consulted 2026-12-17)
27. IAM API: SimulatePrincipalPolicy — <https://docs.aws.amazon.com/IAM/latest/APIReference/API_SimulatePrincipalPolicy.html> (consulted 2026-12-17)
28. Testing IAM policies with the IAM policy simulator — <https://docs.aws.amazon.com/IAM/latest/UserGuide/access_policies_testing-policies.html> (consulted 2026-12-17)
29. Service Authorization Reference: IAM — <https://docs.aws.amazon.com/service-authorization/latest/reference/list_awsidentityandaccessmanagementiam.html> (consulted 2026-12-17)
30. EKS: Assign IAM roles to Kubernetes service accounts (IRSA) — <https://docs.aws.amazon.com/eks/latest/userguide/associate-service-account-role.html> (consulted 2026-12-17)
31. EKS Pod Identity — <https://docs.aws.amazon.com/eks/latest/userguide/pod-identities.html> (consulted 2026-12-17)
32. STS API: AssumeRoleWithWebIdentity — <https://docs.aws.amazon.com/STS/latest/APIReference/API_AssumeRoleWithWebIdentity.html> (consulted 2026-12-17)
33. AWS Signature Version 4 for API requests — <https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_sigv.html> (consulted 2026-12-17)
34. pkg.go.dev: aws-sdk-go-v2/service/ecr — <https://pkg.go.dev/github.com/aws/aws-sdk-go-v2/service/ecr> (consulted 2026-12-17)
35. pkg.go.dev: aws-sdk-go-v2/config — <https://pkg.go.dev/github.com/aws/aws-sdk-go-v2/config> (consulted 2026-12-17)
36. Pull through cache rules — <https://docs.aws.amazon.com/AmazonECR/latest/userguide/pull-through-cache.html> (consulted 2026-12-17)

<!-- Reference definitions for the numbered citations above. -->

[1]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_DescribeImages.html>
[2]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_ImageDetail.html>
[3]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_DescribeImagesFilter.html>
[4]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_ListImages.html>
[5]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_DescribeRepositories.html>
[6]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_BatchDeleteImage.html>
[7]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_ImageFailure.html>
[8]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_PutImageTagMutability.html>
[9]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_GetAuthorizationToken.html>
[10]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/API_UpdateImageStorageClass.html>
[11]: <https://docs.aws.amazon.com/AmazonECR/latest/APIReference/CommonErrors.html>
[12]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/service-quotas.html>
[13]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-tag-mutability.html>
[14]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/delete_image.html>
[15]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-artifact-delete.html>
[16]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/archive_restore_image.html>
[17]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/archive-image.html>
[18]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/LifecyclePolicies.html>
[19]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/lifecycle_policy_parameters.html>
[20]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/registry_auth.html>
[21]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/replication-delete.html>
[22]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/Registries.html>
[23]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/security_iam_id-based-policy-examples.html>
[24]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-push-iam.html>
[25]: <https://docs.aws.amazon.com/service-authorization/latest/reference/list_amazonelasticcontainerregistry.html>
[26]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/security-iam-awsmanpol.html>
[27]: <https://docs.aws.amazon.com/IAM/latest/APIReference/API_SimulatePrincipalPolicy.html>
[28]: <https://docs.aws.amazon.com/IAM/latest/UserGuide/access_policies_testing-policies.html>
[29]: <https://docs.aws.amazon.com/service-authorization/latest/reference/list_awsidentityandaccessmanagementiam.html>
[30]: <https://docs.aws.amazon.com/eks/latest/userguide/associate-service-account-role.html>
[31]: <https://docs.aws.amazon.com/eks/latest/userguide/pod-identities.html>
[32]: <https://docs.aws.amazon.com/STS/latest/APIReference/API_AssumeRoleWithWebIdentity.html>
[33]: <https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_sigv.html>
[34]: <https://pkg.go.dev/github.com/aws/aws-sdk-go-v2/service/ecr>
[35]: <https://pkg.go.dev/github.com/aws/aws-sdk-go-v2/config>
[36]: <https://docs.aws.amazon.com/AmazonECR/latest/userguide/pull-through-cache.html>
