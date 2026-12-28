# 0050. Workload identity towards remote clusters

- Status: accepted
- Date: 2026-12-28
- Deciders: owner ("do everything you propose", 2026-12-24); implementer (mechanics)
- Related: ADR 0005, 0020, 0030, 0043

## Context

A hub reading remote clusters needed a token, a client certificate or a kubeconfig with
embedded credentials: long-lived secrets. The clouds that run most clusters offer workload
identity, which validation rejected for clusters. `kubeconfig` `exec` plugins (the usual way to
use it) need executables the distroless images do not have.

## Decision

1. `auth: {authType: workload-identity, params: {cloud: …}}` for a remote cluster exchanges the
   pod's own cloud identity for a bearer token, in `internal/kube`, with the standard library
   only (ADR 0020):
   - `aws` (`clusterName`, `region`): credentials from EKS Pod Identity (the container
     credentials endpoint) or IRSA (`AssumeRoleWithWebIdentity`), then `aws-iam-authenticator`'s
     token: `k8s-aws-v1.` and the base64url of a presigned STS `GetCallerIdentity` URL (AWS
     Signature Version 4, 60 seconds) with the cluster name in the signed `x-k8s-aws-id` header.
     The URL always names the regional STS endpoint.
   - `gcp`: the metadata server's access token for the pod's service account (Workload
     Identity Federation for GKE).
   - `azure`: Microsoft Entra Workload ID: the projected federated token is exchanged for a
     token of the AKS server application (`params.serverAppId` overrides it).
2. Tokens are cached and renewed five minutes before they expire; projected tokens are re-read
   on every exchange. Token endpoints are never followed through a redirect; their error
   bodies are never reported; every token obtained is registered with the redactor.
3. Endpoints can be redirected only through the cloud SDKs' standard variables
   (`AWS_ENDPOINT_URL_STS`, `GCE_METADATA_HOST`, `AZURE_AUTHORITY_HOST`), which the tests use.
4. Validation (phase 4) requires `params.cloud` and, for `aws`, `clusterName` and `region`.
5. Experimental, like the cloud adapters (ADR 0043): tested against fake endpoints; the EKS
   signature matches the one `aws-sdk-go-v2`'s signer produces for the same inputs.

## Consequences

- No secret to rotate for remote clusters on EKS, GKE or AKS; the per-provider ServiceAccount
  of the chart carries the identity.
- The remote cluster's RBAC binds the read-only ClusterRole to the cloud identity
  (`docs/guides/cluster-access.md`).
- Workload Identity Federation outside the cloud of the cluster (for example a GKE hub reading
  an EKS cluster) works when the pod has the AWS identity; GCP's external-account federation
  from other clouds is not implemented.
