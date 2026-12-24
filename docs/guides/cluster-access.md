# Cluster access

How tidekeeper reads usage from Kubernetes clusters and how phase 6 (preflight) checks that
access. Background and sources: [`docs/research/cluster-access.md`](../research/cluster-access.md).
Decisions: ADR 0003 (topology), 0005 (own minimal client), 0036 (preflight).

tidekeeper only **reads**: `get` and `list` on namespaces, pods, deployments, replicasets,
statefulsets, daemonsets, jobs and cronjobs. It never reads Secrets and never writes to a
cluster (the Lease used for locking lives in tidekeeper's own namespace, ADR 0015).

## 0. Choose a topology

| | Pull (hub) | Push (`collect`) | Mixed |
|---|---|---|---|
| Who reads the cluster | the cleaning run, over the network | a CronJob in each cluster, with its own ServiceAccount | per cluster |
| Network | the run must reach every API server | each cluster only reaches its own API server and the registry | per cluster |
| Credentials | one per remote cluster, held by the run | none across clusters; push permission on one repository | per cluster |
| Freshness | read at plan time | as old as the last snapshot (`maxAge`, default 1 h) | per source |
| Configuration | `usageSources: [{kubernetes: {clusters: [prod-eu]}}]` | `usageSources: [{snapshot: {oci: "registry.example.com/tidekeeper/usage:prod-eu", maxAge: 30m}}]` | both |

![Pull reads each API server; push publishes usage into the registry](../assets/illustrations/topology.gif)

Choose push when API servers are private or restricted by authorized IP ranges (AKS
[authorized IP ranges][aks-ip] or [private clusters][aks-private], EKS
[endpoint access control][eks-endpoint], GKE [network isolation][gke-net]). Every collector writes
only its own snapshot; no leader is needed. Exactly one configuration and one scheduled cleaner
must own each registry (ADR 0038).

![A cluster publishes its usage; a cleaner with no cluster access protects what it runs](../assets/demos/push.gif)

Push setup, in every cluster:

```sh
# config: clusters: [{name: prod-eu, inCluster: true}] plus the registries to protect
tidekeeper-oci collect --config collect.yaml --cluster prod-eu \
  --publish registry.example.com/tidekeeper/usage:prod-eu
```

![collect writes the snapshot as blobs, then a manifest with its artifactType, tagged per cluster](../assets/illustrations/oci-write.gif)

Run it every few minutes and plan right after: images deployed after a snapshot are not seen
until the next one. The snapshot repository needs push permission for the collector and pull
permission for the cleaner; snapshots are never deleted by tidekeeper rules.

[aks-ip]: <https://learn.microsoft.com/en-us/azure/aks/api-server-authorized-ip-ranges>
[aks-private]: <https://learn.microsoft.com/en-us/azure/aks/private-clusters>
[eks-endpoint]: <https://docs.aws.amazon.com/eks/latest/userguide/cluster-endpoint.html>
[gke-net]: <https://cloud.google.com/kubernetes-engine/docs/how-to/authorized-networks>

(Sources consulted 2026-12-22.)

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

## 2. Authentication

| `auth.authType` | Inputs | Notes |
|---|---|---|
| (none, `inCluster: true`) | the pod's ServiceAccount | Token re-read on every request (rotation); CA from the ServiceAccount mount |
| `token` | `secretRefs.token` | A long-lived or bound ServiceAccount token; rotate it |
| `client-cert` | `secretRefs.cert`, `secretRefs.key` | Client certificate issued by the cluster CA |
| `kubeconfig` | `secretRefs.kubeconfig` | Current context only; **embedded** token or client certificate; `exec` plugins, auth providers and `insecure-skip-tls-verify` are refused |

Cloud workload identity towards remote clusters (AKS, EKS or GKE tokens) is not implemented:
validation rejects `workload-identity` for clusters. Use one of the types above, or run a
`collect` in that cluster and publish its snapshot (push topology).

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

The same rules are used by the kind tests (`test/usage/testdata/collector-rbac.yaml`) and
rendered by `charts/tidekeeper/templates/rbac.yaml`.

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

![Workload templates, custom kinds and opt-in Helm history count as usage; node caches do not](../assets/illustrations/usage.gif)

![A tag moves to a new digest; the resolved tag and a running pod's imageID are both protected](../assets/illustrations/tags.gif)

Opt-in extensions (ADR 0039):

- **Custom resources** that run images (Argo, KEDA, Knative...), per cluster. Grant `get, list`
  on each resource to the collector's ClusterRole; preflight checks it.

  ```yaml
  clusters:
    - name: prod-eu
      inCluster: true
      extraWorkloadKinds:
        - {group: argoproj.io, version: v1alpha1, resource: cronworkflows, kind: CronWorkflow,
           imagePaths: ["spec.workflowSpec.templates[*].container.image"], allowEmpty: true}
        - {group: keda.sh, version: v1alpha1, resource: scaledjobs, kind: ScaledJob,
           podSpecPaths: ["spec.jobTargetRef.template.spec"]}
  ```

  An object where the paths find no image fails the collection unless `allowEmpty` is set.
- **Helm release history** (rollback targets): `helmReleases: {namespaces: [apps], revisions: 5,
  acknowledgeSecretAccess: {reason: ...}}`. Only `collect --source helm --publish
  registry.example.com/tidekeeper/usage:prod-eu-helm` reads it, with a separate
  ServiceAccount bound by namespaced Roles to `get, list` on `secrets` (or `configmaps` with
  `driver: configmap`) in those namespaces. Add the published snapshot as a `snapshot` usage
  source. Kubernetes cannot restrict Secret access by label: that identity can read every
  Secret of those namespaces.
- **Last snapshot reuse:** `lastSnapshot: {file: /var/lib/tidekeeper/prod-eu.json, maxAge: 1h}`
  (or `oci:`) keeps each complete collection and reuses it, warned, while the cluster is
  unreachable and the snapshot is younger than `maxAge`.

![The last snapshot is reused while fresh; past maxAge usage is unknown](../assets/illustrations/lastsnapshot.gif)

## 7. Risks

- **Credential scope:** a token for one cluster grants what its RoleBindings grant. Bind only
  the ClusterRole above; the preflight warning catches identities that can read Secrets.
- **Rotation:** in-cluster tokens rotate automatically; `token` and `kubeconfig` secrets must be
  rotated by the operator (prefer short-lived bound tokens).
- **Audit:** every read appears in the cluster's audit log under tidekeeper's identity.
