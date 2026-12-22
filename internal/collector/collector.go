// Package collector reads which images a Kubernetes cluster uses and turns
// them into a usage snapshot (spec 5.1, ADR 0003, 0005, 0024). It only lists
// workloads; it never reads Secrets and never writes.
//
// An image is in use when a Pod (any phase, while it exists) runs it in a
// container, init container or ephemeral container, or when a Deployment
// (even scaled to zero), ReplicaSet (old revisions are rollback targets),
// StatefulSet, DaemonSet, Job or CronJob (even suspended) declares it.
// Node image caches are not usage.
package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// Lister lists a cluster-wide API path (implemented by kube.Client).
type Lister interface {
	List(ctx context.Context, path string, reset func(), item func(json.RawMessage) error) error
}

// TagResolver resolves registry/repository:tag to the manifest digest the
// tag points to now.
type TagResolver interface {
	ResolveTag(ctx context.Context, registry, repository, tag string) (core.Digest, error)
}

// Options configure one collection.
type Options struct {
	Cluster  string
	Client   Lister
	Resolver TagResolver // nil: tag-only references stay unresolved
	Now      time.Time
	// Relevant limits the snapshot to the registries that matter (normalised
	// hosts); nil keeps every registry (exported snapshots).
	Relevant func(registry string) bool
	// Extra are the cluster's extraWorkloadKinds.
	Extra []ExtraKind
}

// object is what one listed item contributes: pod specs (with container
// statuses for pods) and plain image references.
type object struct {
	meta     meta
	specs    []*podSpec
	statuses []containerStatus
	images   []string
}

// kind describes one listed resource and how to read its images.
type kind struct {
	name, path string
	decode     func(json.RawMessage) (object, error)
}

var kinds = []kind{
	{"Pod", "/api/v1/pods", decodePod},
	{"Deployment", "/apis/apps/v1/deployments", decodeTemplate},
	{"ReplicaSet", "/apis/apps/v1/replicasets", decodeTemplate},
	{"StatefulSet", "/apis/apps/v1/statefulsets", decodeTemplate},
	{"DaemonSet", "/apis/apps/v1/daemonsets", decodeTemplate},
	{"Job", "/apis/batch/v1/jobs", decodeTemplate},
	{"CronJob", "/apis/batch/v1/cronjobs", decodeCronJob},
}

// Collect lists every kind and returns the cluster's snapshot. Any list or
// decode error makes the snapshot incomplete (the caller fails closed) and
// is returned.
func Collect(ctx context.Context, o Options) (usage.Snapshot, error) {
	c := &collection{opts: o, cache: map[string]resolved{}}
	snap := usage.Snapshot{Version: usage.SnapshotVersion, Source: o.Cluster, CollectedAt: o.Now.UTC(), Complete: true}
	all := append(slices.Clone(kinds), extraKinds(o.Extra)...)
	for _, k := range all {
		if err := c.listKind(ctx, k); err != nil {
			snap.Complete = false
			return finish(snap, c), fmt.Errorf("cluster %s: %s: %w", o.Cluster, k.name, err)
		}
	}
	return finish(snap, c), nil
}

// collection accumulates one cluster's references.
type collection struct {
	opts       Options
	mu         sync.Mutex
	refs       []usage.Use
	unresolved []usage.Unresolved
	cache      map[string]resolved
}

type resolved struct {
	digest core.Digest
	err    error
}

// listKind lists one resource; partial results of a restarted list are discarded.
func (c *collection) listKind(ctx context.Context, k kind) error {
	var batch []func()
	reset := func() { batch = nil }
	err := c.opts.Client.List(ctx, k.path, reset, func(raw json.RawMessage) error {
		o, err := k.decode(raw)
		if err != nil {
			return err
		}
		w := core.UsageRef{Cluster: c.opts.Cluster, Namespace: o.meta.Namespace, Kind: k.name, Name: o.meta.Name}
		batch = append(batch, func() { c.addObject(ctx, w, o) })
		return nil
	})
	if err != nil {
		return err
	}
	for _, f := range batch {
		f()
	}
	return nil
}

// addObject records every container image of an object's pod specs and its
// plain image references.
func (c *collection) addObject(ctx context.Context, w core.UsageRef, o object) {
	ids := map[string]string{}
	for _, s := range o.statuses {
		ids[s.Name] = s.ImageID
	}
	for _, spec := range o.specs {
		for _, ct := range spec.all() {
			cw := w
			cw.Container = ct.Name
			c.addImage(ctx, cw, ct.Image, ids[ct.Name])
		}
	}
	for _, img := range o.images {
		c.addImage(ctx, w, img, "")
	}
}

// finish sorts and de-duplicates for a deterministic snapshot.
func finish(s usage.Snapshot, c *collection) usage.Snapshot {
	s.References = slices.CompactFunc(sortedUses(c.refs), func(a, b usage.Use) bool { return a == b })
	s.Unresolved = slices.CompactFunc(sortedUnresolved(c.unresolved), func(a, b usage.Unresolved) bool { return a == b })
	return s
}

func sortedUses(us []usage.Use) []usage.Use {
	slices.SortFunc(us, func(a, b usage.Use) int {
		return strings.Compare(useKey(a), useKey(b))
	})
	return us
}

func useKey(u usage.Use) string {
	w := u.Workload
	return strings.Join([]string{u.Registry, u.Repository, string(u.Digest), u.Tag, w.Cluster, w.Namespace, w.Kind, w.Name, w.Container}, "\x00")
}

func sortedUnresolved(us []usage.Unresolved) []usage.Unresolved {
	slices.SortFunc(us, func(a, b usage.Unresolved) int {
		w, x := a.Workload, b.Workload
		ka := strings.Join([]string{a.Registry, a.Repository, a.Tag, w.Namespace, w.Kind, w.Name, w.Container, a.Reason}, "\x00")
		kb := strings.Join([]string{b.Registry, b.Repository, b.Tag, x.Namespace, x.Kind, x.Name, x.Container, b.Reason}, "\x00")
		return strings.Compare(ka, kb)
	})
	return us
}
