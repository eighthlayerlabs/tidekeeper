package validate

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/snapshots"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// checkClusters validates the cluster allowlist (inline or clustersFrom) and
// returns the known cluster names.
func checkClusters(st *state, c *collector) map[string]bool {
	f := st.file
	clusters := f.Clusters
	if f.ClustersFrom != "" {
		if len(f.Clusters) > 0 {
			c.fail("clusters", "clustersFrom", "clusters and clustersFrom are mutually exclusive")
		}
		loaded, err := config.LoadClusters(resolvePath(st.baseDir, f.ClustersFrom))
		if err != nil {
			c.fail("clusters", "clustersFrom", err.Error())
			return map[string]bool{}
		}
		clusters = loaded
	}
	names := map[string]bool{}
	for i, cl := range clusters {
		at := fmt.Sprintf("clusters[%d]", i)
		if names[cl.Name] {
			c.fail("clusters", at+".name", fmt.Sprintf("duplicate cluster name %q", cl.Name))
		}
		names[cl.Name] = true
		checkClusterAccess(cl, at, c)
	}
	return names
}

// checkClusterAccess: in-cluster and a remote endpoint are mutually exclusive.
func checkClusterAccess(cl config.Cluster, at string, c *collector) {
	switch {
	case cl.InCluster && cl.Endpoint != "":
		c.fail("clusters", at, "inCluster and endpoint are mutually exclusive")
	case !cl.InCluster && cl.Endpoint == "":
		c.fail("clusters", at, "set endpoint for a remote cluster or inCluster: true")
	}
}

// checkExternalSources validates names and returns them.
func checkExternalSources(f *config.File, c *collector) map[string]bool {
	names := map[string]bool{}
	for i, e := range f.ExternalUsageSources {
		if names[e.Name] {
			c.fail("external-sources", fmt.Sprintf("externalUsageSources[%d].name", i), fmt.Sprintf("duplicate source name %q", e.Name))
		}
		names[e.Name] = true
		checkSnapshotSource(e.SnapshotSource, fmt.Sprintf("externalUsageSources[%d]", i), c)
	}
	return names
}

// checkUsageSources: with protectInUse, a registry needs a usage source or an
// explicit acknowledgement that its consumers are unmonitored (spec 5.1).
func checkUsageSources(f *config.File, r *config.Registry, base string, clusters, externals map[string]bool, c *collector) {
	eff, err := config.Resolve(f, r, "", config.Settings{})
	if err == nil && *eff.Settings.ProtectInUse {
		switch {
		case len(r.UsageSources) == 0 && r.AcknowledgeUnmonitoredClusters == nil:
			c.fail("usage-sources", base+".usageSources", "protectInUse is on but no usage source is declared; images in use could not be detected. Declare usageSources or set acknowledgeUnmonitoredClusters with a reason")
		case r.AcknowledgeUnmonitoredClusters != nil:
			c.warn("usage-sources", base+".acknowledgeUnmonitoredClusters", "consumers outside the declared usage sources are accepted: "+r.AcknowledgeUnmonitoredClusters.Reason)
		}
	}
	for j, u := range r.UsageSources {
		checkSourceRefs(u, fmt.Sprintf("%s.usageSources[%d]", base, j), clusters, externals, c)
	}
}

func checkSourceRefs(u config.UsageSourceRef, at string, clusters, externals map[string]bool, c *collector) {
	if u.Kubernetes != nil {
		for k, name := range u.Kubernetes.Clusters {
			if !clusters[name] {
				c.fail("usage-sources", fmt.Sprintf("%s.kubernetes.clusters[%d]", at, k), fmt.Sprintf("cluster %q is not declared in clusters/clustersFrom", name))
			}
		}
	}
	if u.External != "" && !externals[u.External] {
		c.fail("usage-sources", at+".external", fmt.Sprintf("external source %q is not declared in externalUsageSources", u.External))
	}
	if u.Snapshot != nil {
		checkSnapshotSource(*u.Snapshot, at+".snapshot", c)
	}
}

// longMaxAge is the snapshot age above which validation warns: deployments
// made after a snapshot (e.g. a rollback to an old image) are invisible until
// the next one (ADR 0038).
const longMaxAge = 6 * time.Hour

// checkSnapshotSource validates an OCI reference and warns about long maxAge.
func checkSnapshotSource(s config.SnapshotSource, at string, c *collector) {
	if s.OCI != "" {
		if _, err := snapshots.ParseRef(s.OCI); err != nil {
			c.fail("usage-sources", at+".oci", err.Error())
		}
	}
	if s.MaxAge == "" {
		return
	}
	if d, err := units.ParseDuration(s.MaxAge); err == nil && d > longMaxAge {
		c.warn("usage-sources", at+".maxAge", fmt.Sprintf("maxAge %s: images deployed after a snapshot are unprotected for up to that long; collect every few minutes and keep maxAge at or below %s", s.MaxAge, longMaxAge))
	}
}

// resolvePath interprets relative paths against the configuration's directory.
func resolvePath(base, p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(base, p)
}
