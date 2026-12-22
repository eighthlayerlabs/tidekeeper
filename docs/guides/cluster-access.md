# Cluster access

How tidekeeper reads usage from Kubernetes clusters and how phase 6 (preflight) checks that
access. Background and sources: [`docs/research/cluster-access.md`](../research/cluster-access.md).
Decisions: ADR 0003 (topology), 0005 (own minimal client), 0036 (preflight).

tidekeeper only **reads**: `get` and `list` on namespaces, pods, deployments, replicasets,
statefulsets, daemonsets, jobs and cronjobs. It never reads Secrets and never writes to a
cluster (the Lease used for locking lives in tidekeeper's own namespace, ADR 0015).

## 1. Allowlist

Every cluster is declared, by name and endpoint, in `clusters` (or a shared `clustersFrom`
file, ADR 0025). A registry names the clusters it reads usage from in
`usageSources[].kubernetes.clusters`; tidekeeper contacts no other cluster. A kubeconfig whose
server differs from the declared endpoint is rejected.

```yaml
clusters:
  - name: prod-eu
    endpoint: https://prod-eu.example.com:6443        # API server URL
    caFile: /etc/tidekeeper/prod-eu-ca.pem            # cluster CA (PEM)
    auth: {authType: token, secretRefs: {token: {file: /var/run/secrets/prod-eu/token}}}
  - name: self
    inCluster: true                                   # the cluster tidekeeper runs in
```

## 2. Authentication (F6)

| `auth.authType` | Inputs | Notes |
|---|---|---|
| (none, `inCluster: true`) | the pod's ServiceAccount | Token re-read on every request (rotation); CA from the ServiceAccount mount |
| `token` | `secretRefs.token` | A long-lived or bound ServiceAccount token; rotate it |
| `client-cert` | `secretRefs.cert`, `secretRefs.key` | Client certificate issued by the cluster CA |
| `kubeconfig` | `secretRefs.kubeconfig` | Current context only; **embedded** token or client certificate; `exec` plugins, auth providers and `insecure-skip-tls-verify` are refused |
| `workload-identity` | — | AKS/EKS/GKE cloud identities: arrive with the collector (F7); fails closed until then |

## 3. Authorization: the read-only ClusterRole

Apply in every cluster tidekeeper reads, bound to tidekeeper's identity (a ServiceAccount for
`inCluster`/`token`, the certificate's user, or the cloud identity's mapped user):

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: tidekeeper-collector
rules:
  - apiGroups: [""]
    resources: [namespaces, pods]
    verbs: [get, list]
  - apiGroups: [apps]
    resources: [deployments, replicasets, statefulsets, daemonsets]
    verbs: [get, list]
  - apiGroups: [batch]
    resources: [jobs, cronjobs]
    verbs: [get, list]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: tidekeeper-collector
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: tidekeeper-collector
subjects:
  - kind: ServiceAccount
    name: tidekeeper
    namespace: tidekeeper
```

The same rules are used by the kind tests (`test/usage/testdata/collector-rbac.yaml`) and will
be rendered by the Helm chart (F11).

## 4. Network

The process running tidekeeper must reach each API server. For public endpoints restricted by
authorized IP ranges, add the egress (NAT) address of the hub; for private clusters use
peering, private endpoints, a VPN or a proxy (`HTTPS_PROXY` is honoured). The push topology
(`collect` snapshots, ADR 0003) avoids cross-cluster network access entirely.

## 5. What preflight checks (phase 6)

For every cluster used by the selected registries, once per run:

1. client configuration (credentials and CA readable, kubeconfig acceptable);
2. DNS, TCP and a verified TLS handshake with the cluster CA;
3. `GET /version` with the credentials (401 → credentials rejected);
4. clock skew against the API server's `Date` header (more than 5 minutes fails);
5. `SelfSubjectAccessReview` for `get` and `list` on every resource above, cluster-wide;
6. a **warning** when the identity can list Secrets (least privilege).

A failed cluster blocks apply for every registry that reads usage from it, unless the registry
sets `acknowledgeUnmonitoredClusters` (then it is a warning, recorded in every run). Snapshot
and external usage sources must be readable and fresher than their `maxAge`.

```sh
tidekeeper-oci preflight --config config.yaml --output-format table
```

## 6. What counts as usage

The collector (ADR 0037) reads every pod (any phase, including init and ephemeral containers)
and the pod templates of Deployments (even scaled to zero), ReplicaSets (old revisions are
rollback targets), StatefulSets, DaemonSets, Jobs and CronJobs (even suspended). Images are
matched by registry, repository and digest; a tag is resolved to its current digest, and a tag
that cannot be resolved blocks its whole repository. Node image caches are not usage.

## 7. Risks

- **Credential scope:** a token for one cluster grants what its RoleBindings grant. Bind only
  the ClusterRole above; the preflight warning catches identities that can read Secrets.
- **Rotation:** in-cluster tokens rotate automatically; `token` and `kubeconfig` secrets must be
  rotated by the operator (prefer short-lived bound tokens).
- **Audit:** every read appears in the cluster's audit log under tidekeeper's identity.
