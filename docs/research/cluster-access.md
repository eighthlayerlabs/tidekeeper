# Research: Read-only cluster access for the tidekeeper hub

Status: research notes, 2026-12-17. Scope: what the hub's own minimal Kubernetes client (Go `net/http`, no client-go) needs to read workload state (pods, replicasets, deployments, statefulsets, daemonsets, jobs, cronjobs, namespaces) from local and remote clusters, using only `get` and `list`. It never reads Secrets.

Conventions:

- Every claim cites a source tag like `[K1]`. The full URL list is in [Sources](#sources). All sources were **consulted 2026-12-17**.
- **UNVERIFIED** marks anything the official pages listed here do not confirm.
- **Recommendation** marks a design suggestion for tidekeeper. These are not facts from the docs.
- All names are fictitious: cluster `prod-eu`, endpoint `https://prod-eu.example.com`, account `111122223333`, and so on.

---

## 1. Kubernetes API basics for the minimal client

### 1.1 List endpoints and pagination

| Resource | List path (all namespaces) | Stable group/version |
|---|---|---|
| Pods | `GET /api/v1/pods` | `v1` |
| Namespaces | `GET /api/v1/namespaces` | `v1` |
| ReplicaSets / Deployments / StatefulSets / DaemonSets | `GET /apis/apps/v1/{replicasets,deployments,statefulsets,daemonsets}` | `apps/v1`, available since v1.9. The beta versions stopped being served in v1.16 [K15] |
| Jobs | `GET /apis/batch/v1/jobs` | `batch/v1` (the CronJob manifest example uses `batch/v1` [K6]) |
| CronJobs | `GET /apis/batch/v1/cronjobs` | `batch/v1`, **stable since v1.21**. `batch/v1beta1` stopped being served in v1.25 [K6][K15] |

The path layout (`/api/v1/...` for the core group, `/apis/<group>/<version>/...` for named groups) follows the API conventions [K1][K17]. That the paths in the table are exactly right is inferred from those conventions; the docs do not list each one verbatim.

Paging (chunking) [K1]:

- Send `?limit=N`. The response's `metadata.continue` holds a token when more items exist. Pass it back as `?limit=N&continue=<token>` and repeat until `continue` is empty.
- `metadata.remainingItemCount` may be present, but the server can omit it [K1].
- "a continue token will expire after a short amount of time (by default 5 minutes) and return a **410 Gone** if more results cannot be returned. In this case, the client will need to start from the beginning or omit the `limit` parameter." [K1]
- Every page of a chunked list keeps the same `resourceVersion`, so together the pages form a consistent snapshot [K1].

**Recommendation:** on a 410 in the middle of a list, discard the partial result and restart that resource's list from the beginning, a bounded number of times. Never merge pages from two different snapshots.

### 1.2 `resourceVersion` semantics for lists [K1]

| Query | Semantics |
|---|---|
| `resourceVersion` unset (with or without `limit`) | **Most Recent**: a consistent read, equivalent to a quorum read. Kubernetes 1.38 serves it from the watch cache; consistent list from the cache has been Stable since v1.34 |
| `resourceVersion="0"` | **Any**: may return arbitrarily stale data. "Clients that cannot tolerate this should not use this semantic." |
| `resourceVersion=X&resourceVersionMatch=NotOlderThan` | Data at least as new as X |
| `resourceVersion=X&resourceVersionMatch=Exact` | Exactly X, or **410 Gone** if unavailable |
| `continue=<token>` | **Continuation**: consistent with the first page. Returns 410 if the token's RV is unavailable |
| `resourceVersionMatch` without `resourceVersion` | Invalid |
| `resourceVersion` other than `"0"` together with `continue` | `400 Bad Request` |

The docs note that `NotOlderThan` is cheaper on the cluster "unless you have strong consistency requirements" [K1].

**Recommendation:** usage detection is safety-critical, because a stale read could cause a still-used image to be deleted. List with `resourceVersion` unset (Most Recent) and paginate with `limit` + `continue`. Do not use `resourceVersion=0`.

### 1.3 `/version`

`GET /version` is a non-resource URL. It appears as a `nonResourceURLs` entry in the audit-policy example [K14]. The `system:public-info-viewer` ClusterRole (bound to authenticated and unauthenticated users) "allows read-only access to non-sensitive information about the cluster" [K3]. The response shape (`major`, `minor`, `gitVersion`, …) and the claim that `/version` belongs to that role are **UNVERIFIED** in the pages consulted.

### 1.4 SelfSubjectAccessReview (SSAR)

- API: `authorization.k8s.io/v1`, kind `SelfSubjectAccessReview`. It "checks whether the current user can perform an action. Not filling in a spec.namespace means 'in all namespaces'. Self is a special case, because users should always be able to check whether they can perform an action" [K5].
- The spec takes exactly one of `resourceAttributes` or `nonResourceAttributes` [K5].
- Endpoint: `POST /apis/authorization.k8s.io/v1/selfsubjectaccessreviews`. The path is inferred from the group/version and the plural; `kubectl auth can-i` uses this API [K2]. The literal path is **UNVERIFIED** as text in the docs.

Request (fictitious):

```json
{
  "apiVersion": "authorization.k8s.io/v1",
  "kind": "SelfSubjectAccessReview",
  "spec": {
    "resourceAttributes": { "group": "apps", "resource": "deployments", "verb": "list" }
  }
}
```

Response status as documented [K2]: `status.allowed: true|false` and `status.denied: true|false`. The docs also mention `reason` and `evaluationError` fields, but this was not re-verified field by field. **Kubernetes v1.38 alpha:** with the `ConditionalAuthorization` feature gate, the status may carry `conditionalDecision` instead of a simple allow or deny [K2]. Treat any response that is not plainly `allowed: true` as "not allowed".

Related reviews: `SelfSubjectRulesReview` lists everything the caller can do in a namespace [K2].

**Recommendation:** at startup, run one SSAR per (resource, verb) pair the hub needs. Also check `secrets` `get`/`list` and **expect `allowed: false`**. Refuse to run, or warn, if the credential can read Secrets, because that means it is over-privileged.

### 1.5 In-cluster configuration

| Item | Value | Source |
|---|---|---|
| API server address | env `KUBERNETES_SERVICE_HOST` + `KUBERNETES_SERVICE_PORT_HTTPS`. Also the Service `kubernetes.default.svc` | [K4] |
| Token | `/var/run/secrets/kubernetes.io/serviceaccount/token` | [K4] |
| CA bundle | `/var/run/secrets/kubernetes.io/serviceaccount/ca.crt` | [K4] |
| Namespace | `/var/run/secrets/kubernetes.io/serviceaccount/namespace` | [K4] |

Note: "Kubernetes does not guarantee that the API server has a valid certificate for the hostname `kubernetes.default.svc`". The control plane is expected to present a valid cert for the IP or hostname in `KUBERNETES_SERVICE_HOST` [K4]. **Recommendation:** connect to the env-var address.

Bound, projected token rotation:

- The default `kube-api-access-*` projected volume holds a TokenRequest token. It expires when the pod is deleted or after its lifespan (1 h by default), and the kubelet refreshes it before expiry [K7]. The generated volume uses `expirationSeconds: 3607` [K7].
- "The kubelet proactively requests rotation for the token if it is older than 80% of its total time-to-live (TTL), or if the token is older than 24 hours. **The application is responsible for reloading the token when it rotates.** It's often good enough for the application to load the token on a schedule (for example: once every 5 minutes)" [K8].
- **Recommendation:** re-read the token file before each cluster scan (or at least every ≤5 min) and on any `401`. Never cache it for the process lifetime.

### 1.6 API Priority and Fairness (APF) and 429

- When a priority level exceeds its concurrency, excess requests are queued or, for `Reject` levels, "immediately be rejected with an HTTP **429** (Too Many Requests)". Under load, "requests can experience increased latency or be dropped with an HTTP 429" [K9].
- APF "is designed to work well with ... clients that ... react to failures of API requests with exponential back-off" [K9].
- That 429 responses carry a `Retry-After` header is **UNVERIFIED**: the APF page consulted does not mention `Retry-After`.
- **Recommendation:** on 429 (and on 5xx), honor `Retry-After` when present. Otherwise use exponential backoff with jitter and a cap, scan clusters sequentially or with low concurrency, and use a moderate `limit` (for example 500, the value in the docs' example [K1]).

---

## 2. Pod fields that represent image usage

From the Pod v1 reference [K10]:

| Field | Meaning |
|---|---|
| `spec.containers[].image`, `spec.initContainers[].image`, `spec.ephemeralContainers[].image` | "image is the container image name". Optional in the schema, so higher-level controllers can default it [K10] |
| `status.containerStatuses[]`, `status.initContainerStatuses[]`, `status.ephemeralContainerStatuses[]` | Per-container status lists. Duplicates or statuses for containers that don't exist are not prevented [K10] |
| `…Statuses[].image` | "the name of container image that the container is running. The container image may not match the image used in the PodSpec, as it may have been resolved by the runtime." [K10] |
| `…Statuses[].imageID` | "the image ID of the container's image. The image ID may not match the image ID of the image used in the PodSpec, as it may have been resolved by the runtime." [K10] |
| `spec.ephemeralContainers` | Added through the `ephemeralcontainers` subresource. They cannot be set when the pod is created [K10] |

**Format of `imageID`:** the Kubernetes reference does **not** specify a format. Values such as `docker-pullable://repo@sha256:…` (dockershim era) or `registry/repo@sha256:…` (containerd) are **UNVERIFIED**: they come from observation, not documentation. The digest format itself (`sha256:<hex>`, `name@sha256:…`, `name:tag@sha256:…` where "only the digest will be used for pulling") is documented in [K11].

**Recommendation:** parse defensively. Strip any `scheme://` prefix, take the substring after the last `@` if it matches `sha256:[0-9a-f]{64}`, and otherwise fall back to `spec…image`. Record both the spec reference and the resolved digest.

**`node.status.images` is NOT usage.** It is the "List of container images on this node" [K12]: images cached on the node, including ones no running pod uses. Do not use it as a usage signal.

---

## 3. Read-only RBAC (no Secrets)

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: tidekeeper-reader
rules:
  - apiGroups: [""]
    resources: ["pods", "namespaces"]
    verbs: ["get", "list"]
  - apiGroups: ["apps"]
    resources: ["replicasets", "deployments", "statefulsets", "daemonsets"]
    verbs: ["get", "list"]
  - apiGroups: ["batch"]
    resources: ["jobs", "cronjobs"]
    verbs: ["get", "list"]
  # Optional / defensive. Usually already granted by system:basic-user (see below).
  - apiGroups: ["authorization.k8s.io"]
    resources: ["selfsubjectaccessreviews"]
    verbs: ["create"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: tidekeeper-reader
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: tidekeeper-reader
subjects:
  - kind: ServiceAccount
    name: tidekeeper-reader
    namespace: tidekeeper
  # For cloud identities, replace/add a User or Group subject, e.g.
  # - kind: Group                 # EKS access-entry Kubernetes group
  #   apiGroup: rbac.authorization.k8s.io
  #   name: tidekeeper-readers
```

Notes:

- Default discovery roles [K3]: `system:basic-user` is bound to `system:authenticated` and "allows a user read-only access to basic information about themselves". `system:discovery` grants API discovery, and `system:public-info-viewer` grants non-sensitive cluster info.
- The SSAR reference states "users should always be able to check whether they can perform an action" [K5]. That `system:basic-user` concretely contains `create` on `selfsubjectaccessreviews` is **UNVERIFIED** as literal rule text in the pages consulted. Keeping the explicit rule costs nothing, and SSAR `create` persists no object (the example response has `creationTimestamp: null` [K2]).
- No `watch` is granted, because tidekeeper runs in batch. The built-in `view` ClusterRole "does not allow viewing Secrets" [K3], but it is much broader than needed (configmaps, services, pod logs…). **Recommendation:** prefer the minimal role above.
- `pods/log`, `pods/exec`, `nodes` and `secrets` are deliberately absent.

---

## 4. Remote cluster authentication per cluster type

Common pattern: the hub sends `Authorization: Bearer <token>` to `https://prod-eu.example.com` and validates TLS with the cluster CA. The exception is a GKE DNS endpoint, which presents a public Google CA cert [G1]. The token source differs per cloud.

### 4.1 AKS (Microsoft Entra ID)

| Topic | Finding |
|---|---|
| Entra integration | AKS supports Entra ID sign-in. Clusters ≥1.24 use the kubelogin exec-plugin kubeconfig format. Local accounts can be disabled (`--disable-local-accounts`) [A1] |
| Token audience | AKS server application ID **`6dae42f8-4368-4678-94ff-3960e28e3630`**: "The token audience for all supported kubelogin authentication methods when accessing AKS". It is the same in all environments. The public client ID for device code, interactive and ROPC is `80faf920-1908-4b52-b5ef-a8e7bedfc67a` [A2] |
| Scope string | Workload identity uses the Entra v2 endpoint and needs scopes as `<resource>/.default` [A3]. Applied to AKS that gives `6dae42f8-4368-4678-94ff-3960e28e3630/.default`, which is **derived** from [A2] + [A3] and not stated verbatim |
| kubelogin modes | `devicecode`, `azurecli`, `interactive`, `spn`, `msi`, `workloadidentity` (plus ROPC, which is discouraged) [A2] |
| `workloadidentity` mode env | `AZURE_CLIENT_ID`, `AZURE_TENANT_ID`, `AZURE_FEDERATED_TOKEN_FILE`, `AZURE_AUTHORITY_HOST` [A2] |
| Authorization options | Kubernetes RBAC with Entra identities, or Azure RBAC for Kubernetes authorization [A4][A5] |
| Built-in Azure RBAC role | **Azure Kubernetes Service RBAC Reader**: "read-only access to see most objects in a namespace. It doesn't allow viewing roles or role bindings. **This role doesn't allow viewing Secrets**". It can be scoped to `$AKS_ID/namespaces/<ns>` [A5] |
| Custom role | Azure RBAC allows custom role definitions with Kubernetes data actions (example "AKS Deployment Reader") [A5]. **Recommendation:** a custom role limited to the 8 resources is tighter than RBAC Reader |
| Authorized IP ranges | Up to 200 ranges (2,000 with API Server VNet Integration). Not usable with private clusters [A6] |
| Private cluster | The API server is reached through a Private Link private endpoint and a private DNS zone linked to the cluster VNet. Hub access needs VNet connectivity (peering/hub-spoke) and DNS [A7] |

How the hub gets an AKS token:

- **Hub on AKS:** Microsoft Entra Workload ID. Annotate the ServiceAccount and label the pod (§5). The webhook injects `AZURE_FEDERATED_TOKEN_FILE`, and you should "not hard-code a path" [A3]. Exchange the federated token at the Entra v2 token endpoint for scope `6dae42f8-…/.default` (derived, see above).
- **Hub elsewhere** (EKS, GKE, on-prem): use an Entra app or user-assigned identity with a federated identity credential that trusts the hub cluster's OIDC issuer. At most 20 federated identity credentials per managed identity [A3]. Configuring that for a non-AKS issuer is **UNVERIFIED** here (no cross-cloud page was consulted).
- How Kubernetes RBAC names a managed identity or service principal in a `subjects` entry (object ID vs. app ID) is **UNVERIFIED**. With Azure RBAC for Kubernetes, the role assignment avoids this question [A5].

### 4.2 EKS

| Topic | Finding |
|---|---|
| Access entries | "EKS access entries are the best way to grant users access to the Kubernetes API". Requires authentication mode `API_AND_CONFIG_MAP` or `API`, and the change cannot be reverted [E1][E2] |
| `aws-auth` ConfigMap | "**The aws-auth ConfigMap is deprecated.**" [E3] |
| Access policies | Fixed AWS-managed sets of allow rules; you can't create or modify them. If none fits, "create Kubernetes RBAC objects. Then specify Kubernetes group names for your access entries" [E4] |
| `AmazonEKSViewPolicy` | get/list/watch on apps/batch/core workload resources, configmaps, pods/log, serviceaccounts, namespaces, … **Secrets are not listed** [E4] |
| `AmazonEKSAdminViewPolicy` | "list/view all resources … **Note this includes Kubernetes Secrets**". Do not use it [E4] |
| **Recommendation** | Create an access entry for the hub's IAM role with Kubernetes group `tidekeeper-readers`, bound to `tidekeeper-reader` (§3), and no access policy. That is tighter than `AmazonEKSViewPolicy`, which also grants `pods/log` and `configmaps` |
| Token format | `aws eks get-token` returns an `ExecCredential` (`client.authentication.k8s.io/v1beta1`) with `status.token: "k8s-aws-v1.…"` and an `expirationTimestamp` [E5]. `--role-arn` assumes another role before signing [E5] |
| Token internals | That the token is `k8s-aws-v1.` + base64url(presigned STS `GetCallerIdentity` URL) signed with header `x-k8s-aws-id: <cluster-name>` is **UNVERIFIED** in official AWS docs. It is documented by the upstream aws-iam-authenticator project, which is not on our allowed-source list. The token's validity window (commonly cited as 15 min) is also **UNVERIFIED**. STS `GetCallerIdentity` itself needs no IAM permission ("you can still perform this operation" even when explicitly denied) [E6] |
| Endpoint access | Public by default. Options: public, public + private, or private only. `publicAccessCidrs` restricts the public endpoint and does not affect the private one. Private access is controlled by the cluster security group [E7] |

How the hub gets AWS credentials (to sign the token):

- **IRSA:** annotate the ServiceAccount with `eks.amazonaws.com/role-arn` [E8].
- **EKS Pod Identity:** "doesn't use an annotation on the service account". Instead you create an association (`aws eks create-pod-identity-association --cluster-name … --role-arn … --namespace … --service-account …`) [E9]. It needs the Pod Identity Agent DaemonSet (not needed on Auto Mode), and the role trust policy must allow principal `pods.eks.amazonaws.com` [E10].

### 4.3 GKE

| Topic | Finding |
|---|---|
| Authentication | GKE "accept[s] Google Cloud user and service account identities, by validating the credentials presented by kubectl and retrieving the email address". Credentials **must include the `userinfo.email` OAuth scope**. Compute Engine default credentials do not include it unless added [G2] |
| Legacy auth | Static password and pre-provisioned client cert are "disabled by default on all new clusters" [G2] |
| From another GKE cluster | "use Workload Identity Federation for GKE to configure your Pod to run as an IAM service account" [G2] |
| Without gcloud | Static kubeconfig using `gke-gcloud-auth-plugin --use_application_default_credentials`. The IP-based endpoint needs `certificate-authority-data`. The DNS-based endpoint presents a public Google CA cert [G2]. That a raw Google OAuth2 access token sent as `Bearer` works directly (which is what the plugin produces) is **UNVERIFIED** in the pages consulted |
| IAM vs RBAC | Authorization through IAM or Kubernetes RBAC. RBAC subjects can be the IAM SA email, e.g. `--user=sa@PROJECT.iam.gserviceaccount.com` [G2][G3] |
| `roles/container.viewer` | "read-only access to resources within GKE clusters, such as nodes, pods, and GKE API objects". Its permission list contains **no `container.secrets.*`** (unlike `roles/container.editor`). It includes `container.clusters.connect`, `container.clusters.get`, `pods.list`, `cronJobs.list`… [G4] |
| **Recommendation** | Grant `roles/container.clusterViewer` (**UNVERIFIED**: not checked) or `roles/container.viewer` only for connect, and authorize data access through Kubernetes RBAC (§3). `container.viewer` alone is broader (configmaps, nodes, events…) |
| DNS-based endpoint | A unique, immutable FQDN per control plane, reachable "from any network reachable by Google Cloud APIs", with no bastion needed. Gated by IAM `container.clusters.connect` (`roles/container.developer` or `roles/container.viewer`), optionally VPC Service Controls. Example host shape `gke-<hash>-<num>.<location>.gke.goog` [G1][G5] |
| IP-based endpoint | Authorized networks: up to 100 [G5]. Allowlisting all Google Cloud external IPs is discouraged [G5] |
| KSA tokens / client certs on the DNS endpoint | Disabled by default. Can be enabled, but IAM is the recommended path [G1] |

### 4.4 Generic clusters (kubeconfig with a ServiceAccount)

| Option | Facts |
|---|---|
| TokenRequest (`kubectl create token <sa> --duration …`) | Short-lived. "the actual duration of the issued token might be shorter, or could even be longer" [K8]. The API is `TokenRequest` (`authentication.k8s.io/v1`) [K16] |
| Long-lived Secret token (`type: kubernetes.io/service-account-token`) | "a legacy mechanism that provides long-lived ServiceAccount credentials" [K13]. "These tokens don't expire and don't rotate" [K18]. The project "recommends you avoid this approach" [K18]. The legacy token cleaner invalidates *auto-generated* unused tokens; it checks every 24 h [K7] |
| Client certificates | A cert signed by the cluster CA (`--client-ca-file`). CN → username, O → groups [K19]. Kubernetes has no built-in revocation for these; **UNVERIFIED** in the pages consulted |

**Recommendation:** prefer TokenRequest tokens with an explicit expiry, rotated by an external job, over Secret-based tokens. Bind them to the §3 ClusterRole.

---

## 5. ServiceAccount annotations and labels for workload identity

| Cloud | Kind | Exact syntax | Source |
|---|---|---|---|
| Azure (Workload ID) | SA annotation | `azure.workload.identity/client-id: "<client-id>"` (optional `azure.workload.identity/tenant-id`, `azure.workload.identity/service-account-token-expiration`, range 3600–86400, default 3600) | [A3] |
| Azure | **Pod label** (required) | `azure.workload.identity/use: "true"`. Only pods with this label are mutated by the webhook | [A3] |
| AWS IRSA | SA annotation | `eks.amazonaws.com/role-arn: arn:aws:iam::111122223333:role/tidekeeper-hub` | [E8] |
| AWS EKS Pod Identity | none | No annotation. Create a Pod Identity association (cluster + namespace + SA → role) | [E9] |
| GKE (impersonation) | SA annotation | `iam.gke.io/gcp-service-account: IAM_SA_NAME@IAM_SA_PROJECT_ID.iam.gserviceaccount.com`, plus `roles/iam.workloadIdentityUser` for `serviceAccount:PROJECT_ID.svc.id.goog[NAMESPACE/KSA_NAME]`. "Both the IAM allow policy **and** the annotation are required" | [G6] |
| GKE (direct principal) | none | Grant IAM directly to `principal://iam.googleapis.com/projects/PROJECT_NUMBER/locations/global/workloadIdentityPools/PROJECT_ID.svc.id.goog/subject/ns/NAMESPACE/sa/KSA_NAME` | [G6] |

Example (Azure hub):

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: tidekeeper-hub
  namespace: tidekeeper
  annotations:
    azure.workload.identity/client-id: "00000000-0000-0000-0000-000000000000"
---
# pod template excerpt
metadata:
  labels:
    azure.workload.identity/use: "true"
spec:
  serviceAccountName: tidekeeper-hub
```

Whether the GKE direct-principal form is accepted for authenticating to *another* GKE cluster's control plane is **UNVERIFIED**. [G2] documents the IAM-service-account (impersonation) path.

---

## 6. Network: the hub's egress IP (for allowlists)

| Cloud | How egress is determined | Source |
|---|---|---|
| AKS | `outboundType`: `loadBalancer` (AKS-assigned public IP), `managedNATGateway` / `userAssignedNATGateway` (Azure NAT Gateway, StandardV2 by default from API 2026-06-01), `userDefinedRouting` (you route, e.g. a firewall), `none`, `block` (preview). Authorized IP ranges must include "the cluster egress IP address (firewall, NAT gateway, or other address, depending on your outbound type)" | [A8][A6] |
| EKS | Nodes in private subnets reach the internet through a **public NAT gateway**, which must be associated with an Elastic IP at creation. That Elastic IP is the egress IP to allowlist | [E11] |
| GKE | Private nodes use **Cloud NAT**. NAT IPs can be auto-allocated (`--auto-allocate-nat-external-ips`) or reserved manually. Reserve them manually when you need a stable allowlist | [G7] |

**Recommendation:** a static or reserved egress IP is a prerequisite for remote clusters that use AKS authorized IP ranges, EKS `publicAccessCidrs` or GKE authorized networks. Private-only endpoints need private connectivity (peering, Private Link or PSC) instead. The GKE DNS endpoint avoids IP allowlisting entirely [G1].

---

## 7. Risks and audit

| Risk | Notes |
|---|---|
| Over-broad scope | `AmazonEKSAdminViewPolicy` includes Secrets [E4]. `roles/container.editor` includes `container.secrets.*` [G4]. AKS RBAC Writer can access Secrets [A5]. **Use the §3 role and verify with SSAR (§1.4)** |
| Hidden broadness of "view" roles | `AmazonEKSViewPolicy` and `container.viewer` grant `pods/log`, configmaps and more [E4][G4]. Logs may contain sensitive data. Prefer custom RBAC |
| Token rotation | In-cluster tokens rotate and the app must re-read them [K8]. Entra tokens expire 24 h after issuance per the AKS WI page [A3]. Secret-based KSA tokens never expire [K18] |
| Stale data | Avoid `resourceVersion=0` (§1.2) |
| Audit, AKS | Resource logs `kube-audit` and `kube-audit-admin`. **`kube-audit-admin` excludes get and list events**, so hub reads appear only in `kube-audit` (costly) [A9] |
| Audit, EKS | Control plane log type `audit` sent to CloudWatch Logs, enabled per cluster. Delivery is best-effort [E12] |
| Audit, GKE | Kubernetes audit logs under service `k8s.io`. Admin Activity logs are always on. **Data Access logs are disabled by default** [G8]. Whether GKE get/list reads land in Data Access logs is **UNVERIFIED** |
| Audit, generic | Audit levels `None`/`Metadata`/`Request`/`RequestResponse` via audit policy [K14] |
| Kubernetes access by SSAR | `create` on `selfsubjectaccessreviews` reveals only the caller's own permissions [K5] |

---

## Sources

All consulted 2026-12-17.

| Tag | URL |
|---|---|
| K1 | <https://kubernetes.io/docs/reference/using-api/api-concepts/> |
| K2 | <https://kubernetes.io/docs/reference/access-authn-authz/authorization/> |
| K3 | <https://kubernetes.io/docs/reference/access-authn-authz/rbac/> |
| K4 | <https://kubernetes.io/docs/tasks/run-application/access-api-from-pod/> |
| K5 | <https://kubernetes.io/docs/reference/kubernetes-api/authorization-resources/self-subject-access-review-v1/> |
| K6 | <https://kubernetes.io/docs/concepts/workloads/controllers/cron-jobs/> |
| K7 | <https://kubernetes.io/docs/reference/access-authn-authz/service-accounts-admin/> |
| K8 | <https://kubernetes.io/docs/tasks/configure-pod-container/configure-service-account/> |
| K9 | <https://kubernetes.io/docs/concepts/cluster-administration/flow-control/> |
| K10 | <https://kubernetes.io/docs/reference/kubernetes-api/workload-resources/pod-v1/> |
| K11 | <https://kubernetes.io/docs/concepts/containers/images/> |
| K12 | <https://kubernetes.io/docs/reference/kubernetes-api/cluster-resources/node-v1/> |
| K13 | <https://kubernetes.io/docs/concepts/configuration/secret/> |
| K14 | <https://kubernetes.io/docs/tasks/debug/debug-cluster/audit/> |
| K15 | <https://kubernetes.io/docs/reference/using-api/deprecation-guide/> |
| K16 | <https://kubernetes.io/docs/reference/kubernetes-api/authentication-resources/token-request-v1/> |
| K17 | <https://kubernetes.io/docs/concepts/overview/kubernetes-api/> |
| K18 | <https://kubernetes.io/docs/concepts/security/service-accounts/> |
| K19 | <https://kubernetes.io/docs/reference/access-authn-authz/authentication/> |
| A1 | <https://learn.microsoft.com/en-us/azure/aks/enable-authentication-microsoft-entra-id> |
| A2 | <https://learn.microsoft.com/en-us/azure/aks/kubelogin-authentication> |
| A3 | <https://learn.microsoft.com/en-us/azure/aks/workload-identity-overview> |
| A4 | <https://learn.microsoft.com/en-us/azure/aks/concepts-identity> |
| A5 | <https://learn.microsoft.com/en-us/azure/aks/manage-azure-rbac> |
| A6 | <https://learn.microsoft.com/en-us/azure/aks/api-server-authorized-ip-ranges> |
| A7 | <https://learn.microsoft.com/en-us/azure/aks/private-clusters> |
| A8 | <https://learn.microsoft.com/en-us/azure/aks/egress-outboundtype> |
| A9 | <https://learn.microsoft.com/en-us/azure/aks/monitor-aks> |
| E1 | <https://docs.aws.amazon.com/eks/latest/userguide/access-entries.html> |
| E2 | <https://docs.aws.amazon.com/eks/latest/userguide/setting-up-access-entries.html> |
| E3 | <https://docs.aws.amazon.com/eks/latest/userguide/auth-configmap.html> |
| E4 | <https://docs.aws.amazon.com/eks/latest/userguide/access-policy-permissions.html> |
| E5 | <https://docs.aws.amazon.com/cli/latest/reference/eks/get-token.html> |
| E6 | <https://docs.aws.amazon.com/STS/latest/APIReference/API_GetCallerIdentity.html> |
| E7 | <https://docs.aws.amazon.com/eks/latest/userguide/cluster-endpoint.html> |
| E8 | <https://docs.aws.amazon.com/eks/latest/userguide/associate-service-account-role.html> |
| E9 | <https://docs.aws.amazon.com/eks/latest/userguide/pod-id-association.html> |
| E10 | <https://docs.aws.amazon.com/eks/latest/userguide/pod-identities.html> |
| E11 | <https://docs.aws.amazon.com/vpc/latest/userguide/vpc-nat-gateway.html> |
| E12 | <https://docs.aws.amazon.com/eks/latest/userguide/control-plane-logs.html> |
| G1 | <https://docs.cloud.google.com/kubernetes-engine/docs/concepts/network-isolation.md.txt> |
| G2 | <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/api-server-authentication.md.txt> |
| G3 | <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/role-based-access-control.md.txt> |
| G4 | <https://docs.cloud.google.com/iam/docs/roles-permissions/container.md.txt> |
| G5 | <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/latest/network-isolation.md.txt> |
| G6 | <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/workload-identity.md.txt> |
| G7 | <https://docs.cloud.google.com/nat/docs/gke-example.md.txt> |
| G8 | <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/audit-logging.md.txt> |

<!-- Reference definitions for the numbered citations above. -->

[A1]: <https://learn.microsoft.com/en-us/azure/aks/enable-authentication-microsoft-entra-id>
[A2]: <https://learn.microsoft.com/en-us/azure/aks/kubelogin-authentication>
[A3]: <https://learn.microsoft.com/en-us/azure/aks/workload-identity-overview>
[A4]: <https://learn.microsoft.com/en-us/azure/aks/concepts-identity>
[A5]: <https://learn.microsoft.com/en-us/azure/aks/manage-azure-rbac>
[A6]: <https://learn.microsoft.com/en-us/azure/aks/api-server-authorized-ip-ranges>
[A7]: <https://learn.microsoft.com/en-us/azure/aks/private-clusters>
[A8]: <https://learn.microsoft.com/en-us/azure/aks/egress-outboundtype>
[A9]: <https://learn.microsoft.com/en-us/azure/aks/monitor-aks>
[E1]: <https://docs.aws.amazon.com/eks/latest/userguide/access-entries.html>
[E2]: <https://docs.aws.amazon.com/eks/latest/userguide/setting-up-access-entries.html>
[E3]: <https://docs.aws.amazon.com/eks/latest/userguide/auth-configmap.html>
[E4]: <https://docs.aws.amazon.com/eks/latest/userguide/access-policy-permissions.html>
[E5]: <https://docs.aws.amazon.com/cli/latest/reference/eks/get-token.html>
[E6]: <https://docs.aws.amazon.com/STS/latest/APIReference/API_GetCallerIdentity.html>
[E7]: <https://docs.aws.amazon.com/eks/latest/userguide/cluster-endpoint.html>
[E8]: <https://docs.aws.amazon.com/eks/latest/userguide/associate-service-account-role.html>
[E9]: <https://docs.aws.amazon.com/eks/latest/userguide/pod-id-association.html>
[G1]: <https://docs.cloud.google.com/kubernetes-engine/docs/concepts/network-isolation.md.txt>
[G2]: <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/api-server-authentication.md.txt>
[G3]: <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/role-based-access-control.md.txt>
[G4]: <https://docs.cloud.google.com/iam/docs/roles-permissions/container.md.txt>
[G5]: <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/latest/network-isolation.md.txt>
[G6]: <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/workload-identity.md.txt>
[G7]: <https://docs.cloud.google.com/nat/docs/gke-example.md.txt>
[G8]: <https://docs.cloud.google.com/kubernetes-engine/docs/how-to/audit-logging.md.txt>
[K1]: <https://kubernetes.io/docs/reference/using-api/api-concepts/>
[K2]: <https://kubernetes.io/docs/reference/access-authn-authz/authorization/>
[K3]: <https://kubernetes.io/docs/reference/access-authn-authz/rbac/>
[K4]: <https://kubernetes.io/docs/tasks/run-application/access-api-from-pod/>
[K5]: <https://kubernetes.io/docs/reference/kubernetes-api/authorization-resources/self-subject-access-review-v1/>
[K6]: <https://kubernetes.io/docs/concepts/workloads/controllers/cron-jobs/>
[K7]: <https://kubernetes.io/docs/reference/access-authn-authz/service-accounts-admin/>
[K8]: <https://kubernetes.io/docs/tasks/configure-pod-container/configure-service-account/>
[K9]: <https://kubernetes.io/docs/concepts/cluster-administration/flow-control/>
[E10]: <https://docs.aws.amazon.com/eks/latest/userguide/pod-identities.html>
[E11]: <https://docs.aws.amazon.com/vpc/latest/userguide/vpc-nat-gateway.html>
[E12]: <https://docs.aws.amazon.com/eks/latest/userguide/control-plane-logs.html>
[K10]: <https://kubernetes.io/docs/reference/kubernetes-api/workload-resources/pod-v1/>
[K11]: <https://kubernetes.io/docs/concepts/containers/images/>
[K12]: <https://kubernetes.io/docs/reference/kubernetes-api/cluster-resources/node-v1/>
[K13]: <https://kubernetes.io/docs/concepts/configuration/secret/>
[K14]: <https://kubernetes.io/docs/tasks/debug/debug-cluster/audit/>
[K15]: <https://kubernetes.io/docs/reference/using-api/deprecation-guide/>
[K16]: <https://kubernetes.io/docs/reference/kubernetes-api/authentication-resources/token-request-v1/>
[K17]: <https://kubernetes.io/docs/concepts/overview/kubernetes-api/>
[K18]: <https://kubernetes.io/docs/concepts/security/service-accounts/>
[K19]: <https://kubernetes.io/docs/reference/access-authn-authz/authentication/>
