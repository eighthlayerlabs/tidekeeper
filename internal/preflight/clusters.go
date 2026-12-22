package preflight

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// CollectorAccess is what the usage collector needs on every cluster
// (spec 4.1, ADR 0005): get and list on these resources, cluster-wide.
var CollectorAccess = []kube.Access{
	{Resource: "namespaces"},
	{Resource: "pods"},
	{Group: "apps", Resource: "deployments"},
	{Group: "apps", Resource: "replicasets"},
	{Group: "apps", Resource: "statefulsets"},
	{Group: "apps", Resource: "daemonsets"},
	{Group: "batch", Resource: "jobs"},
	{Group: "batch", Resource: "cronjobs"},
}

// ClusterResult is the preflight of one allowlisted cluster.
type ClusterResult struct {
	Name   string
	Path   string // clusters[i]
	Checks []validate.Check
}

// Failed reports whether any check failed.
func (r ClusterResult) Failed() bool {
	return slices.ContainsFunc(r.Checks, func(c validate.Check) bool { return c.Status == validate.StatusFail })
}

// usedClusters returns the indexes of the allowlisted clusters that the
// selected registries read usage from, in allowlist order.
func usedClusters(o Options) []int {
	used := map[string]bool{}
	for i := range o.File.Registries {
		r := &o.File.Registries[i]
		if o.Registry == "" || r.Name == o.Registry {
			for _, n := range usageClusters(r) {
				used[n] = true
			}
		}
	}
	var out []int
	for i, cl := range o.Clusters {
		if used[cl.Name] {
			out = append(out, i)
		}
	}
	return out
}

// usageClusters lists the clusters named by a registry's kubernetes usage sources.
func usageClusters(r *config.Registry) []string {
	var out []string
	for _, src := range r.UsageSources {
		if src.Kubernetes != nil {
			out = append(out, src.Kubernetes.Clusters...)
		}
	}
	return out
}

// checkCluster: client configuration, DNS, TCP, TLS, credentials (GET
// /version), clock skew, SelfSubjectAccessReview for every resource the
// collector reads, and a warning when the identity can read Secrets.
func checkCluster(ctx context.Context, o Options, i int) ClusterResult {
	cl := o.Clusters[i]
	c := &checks{name: cl.Name, path: fmt.Sprintf("clusters[%d]", i), kind: "cluster"}
	client, err := o.Kube(cl)
	if err != nil {
		c.add(validate.StatusFail, "cluster-config", "%v", err)
		return ClusterResult{Name: cl.Name, Path: c.path, Checks: c.list}
	}
	host, cfg := client.Endpoint()
	if checkNetwork(ctx, o, providers.Endpoint{Host: host, TLS: cfg.TLS}, c) && checkKubeAPI(ctx, o, client, c) {
		checkAccess(ctx, client, accessFor(cl), c)
	}
	return ClusterResult{Name: cl.Name, Path: c.path, Checks: c.list}
}

func checkKubeAPI(ctx context.Context, o Options, client *kube.Client, c *checks) bool {
	v, err := client.ServerVersion(ctx)
	switch {
	case errors.Is(err, kube.ErrUnauthorized):
		c.add(validate.StatusFail, "credentials", "%v", err)
		return false
	case err != nil:
		c.add(validate.StatusFail, "api", "GET /version failed: %v", err)
		return false
	}
	c.add(validate.StatusOK, "credentials", "API server %s accepts the credentials", v.GitVersion)
	checkClock(o.Now, v.Date, c)
	return true
}

// accessFor is CollectorAccess plus the cluster's extraWorkloadKinds.
func accessFor(cl config.Cluster) []kube.Access {
	out := slices.Clone(CollectorAccess)
	for _, k := range cl.ExtraWorkloadKinds {
		out = append(out, kube.Access{Group: k.Group, Resource: k.Resource})
	}
	return out
}

func checkAccess(ctx context.Context, client *kube.Client, resources []kube.Access, c *checks) {
	var denied []string
	for _, res := range resources {
		for _, verb := range []string{"get", "list"} {
			a := res
			a.Verb = verb
			ok, _, err := client.CanI(ctx, a)
			if err != nil {
				c.add(validate.StatusFail, "access-review", "SelfSubjectAccessReview failed: %v", err)
				return
			}
			if !ok {
				denied = append(denied, verb+" "+resourceName(a))
			}
		}
	}
	if len(denied) > 0 {
		c.add(validate.StatusFail, "access-review", "missing permissions: %v (usage would be incomplete)", denied)
	} else {
		c.add(validate.StatusOK, "access-review", "get and list allowed on every resource the collector reads")
	}
	if ok, _, err := client.CanI(ctx, kube.Access{Verb: "list", Resource: "secrets"}); err == nil && ok {
		c.add(validate.StatusWarn, "least-privilege", "this identity can list Secrets; tidekeeper never needs that: bind only the read-only collector role")
	}
}

func resourceName(a kube.Access) string {
	if a.Group == "" {
		return a.Resource
	}
	return a.Resource + "." + a.Group
}

// clusterEffects turns failed clusters into registry checks: apply is
// blocked unless the registry acknowledges unmonitored clusters.
func clusterEffects(o Options, r *config.Registry, failed map[string]bool, c *checks) {
	for _, n := range usageClusters(r) {
		switch {
		case !failed[n]:
		case reusable(o, n) == nil:
			c.add(validate.StatusWarn, "usage-cluster", "cluster %s failed preflight; its last snapshot is fresh and will be reused (lastSnapshot)", n)
		case r.AcknowledgeUnmonitoredClusters != nil:
			c.add(validate.StatusWarn, "usage-cluster", "cluster %s failed preflight; continuing because unmonitored clusters are acknowledged", n)
		default:
			c.add(validate.StatusFail, "usage-cluster", "cluster %s failed preflight: usage would be incomplete", n)
		}
	}
}

// reusable reports whether the named cluster has a reusable last snapshot.
func reusable(o Options, name string) error {
	for _, cl := range o.Clusters {
		if cl.Name == name && cl.LastSnapshot != nil && o.ReuseLast != nil {
			return o.ReuseLast(cl)
		}
	}
	return errors.New("no lastSnapshot")
}

// checkSnapshotSources verifies snapshot and external usage sources:
// readable and fresher than their maxAge.
func checkSnapshotSources(o Options, r *config.Registry, c *checks) {
	if o.Sources == nil {
		return
	}
	for i, src := range r.UsageSources {
		if src.Kubernetes != nil {
			continue
		}
		if note := o.Sources.Check(src); note != "" {
			c.add(validate.StatusFail, "usage-source", "usageSources[%d]: %s", i, note)
		} else {
			c.add(validate.StatusOK, "usage-source", "usageSources[%d] readable and fresh", i)
		}
	}
}
