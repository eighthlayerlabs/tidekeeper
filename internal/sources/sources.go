// Package sources loads the usage snapshots declared by each registry's
// usageSources (ADR 0003). Any source that cannot be read, is stale or is not
// available in this run (offline, no collector) yields an incomplete
// snapshot, so the decision engine fails closed (unknown-usage) for that
// registry.
package sources

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// DefaultMaxAge applies to snapshot sources without maxAge. Deployments made
// after a snapshot are invisible until the next one, so the default is
// short (ADR 0038); collect every few minutes.
const DefaultMaxAge = time.Hour

// Loader resolves usage per registry.
type Loader struct {
	File    *config.File
	BaseDir string           // directory of the configuration file
	Now     time.Time        // reference time for freshness
	Extra   []usage.Snapshot // snapshots given on the command line, applied to every registry
	// Collect returns one cluster's usage (the caller memoises it per run);
	// nil leaves kubernetes sources unknown (fail-closed).
	Collect func(cluster string) (usage.Snapshot, error)
	// FetchOCI and FetchHTTPS read remote snapshots (push topology); nil in
	// offline runs, which makes those sources unknown (fail-closed).
	FetchOCI   func(ref string) (usage.Snapshot, error)
	FetchHTTPS func(url string) (usage.Snapshot, error)
}

// Result is the usage of one registry plus human-readable notes about sources
// that could not be used.
type Result struct {
	Index *usage.Index
	Notes []string
}

// ForRegistry loads every usage source of r.
func (l Loader) ForRegistry(r *config.Registry) Result {
	snaps := append([]usage.Snapshot(nil), l.Extra...)
	var notes []string
	for i, src := range r.UsageSources {
		if src.Kubernetes != nil && l.Collect != nil {
			ks, kn := l.loadClusters(src.Kubernetes.Clusters)
			snaps = append(snaps, ks...)
			for _, n := range kn {
				notes = append(notes, fmt.Sprintf("usageSources[%d]: %s", i, n))
			}
			continue
		}
		s, note := l.load(src)
		if note != "" {
			notes = append(notes, fmt.Sprintf("usageSources[%d]: %s", i, note))
		}
		snaps = append(snaps, s)
	}
	return Result{Index: usage.NewIndex(snaps...), Notes: notes}
}

// loadClusters collects each cluster; a failed collection is an incomplete
// snapshot, so every registry it feeds fails closed (unknown-usage).
func (l Loader) loadClusters(clusters []string) ([]usage.Snapshot, []string) {
	var snaps []usage.Snapshot
	var notes []string
	for _, name := range clusters {
		s, err := l.Collect(name)
		switch {
		case err != nil && s.Complete:
			// A reused last snapshot (ADR 0003): usage known, always warned.
			notes = append(notes, fmt.Sprintf("cluster %s: %v", name, err))
		case err != nil:
			s.Source, s.Complete = name, false
			notes = append(notes, fmt.Sprintf("cluster %s: %v; usage unknown", name, err))
		}
		snaps = append(snaps, s)
	}
	return snaps, notes
}

// Check loads one snapshot or external source and returns why it cannot be
// used ("" when it is readable and fresh). Kubernetes sources are checked by
// preflight against the clusters themselves.
func (l Loader) Check(src config.UsageSourceRef) string {
	_, note := l.load(src)
	return note
}

// load reads one source; failures become an incomplete snapshot.
func (l Loader) load(src config.UsageSourceRef) (usage.Snapshot, string) {
	switch {
	case src.Snapshot != nil && src.Snapshot.File != "":
		return l.loadFile(*src.Snapshot)
	case src.Snapshot != nil && src.Snapshot.OCI != "":
		return l.loadRemote(src.Snapshot.OCI, src.Snapshot.MaxAge, l.FetchOCI)
	case src.Snapshot != nil && src.Snapshot.HTTPS != "":
		return l.loadRemote(src.Snapshot.HTTPS, src.Snapshot.MaxAge, l.FetchHTTPS)
	case src.Kubernetes != nil:
		return incomplete("kubernetes", "no Kubernetes collector in this run; usage unknown")
	default:
		return l.loadExternal(src.External)
	}
}

func (l Loader) loadExternal(name string) (usage.Snapshot, string) {
	for _, e := range l.File.ExternalUsageSources {
		if e.Name == name {
			return l.load(config.UsageSourceRef{Snapshot: &e.SnapshotSource})
		}
	}
	return incomplete(name, "external source "+name+" is not declared; usage unknown")
}

// loadFile reads a snapshot file and checks its freshness against maxAge.
func (l Loader) loadFile(s config.SnapshotSource) (usage.Snapshot, string) {
	path := s.File
	if !filepath.IsAbs(path) {
		path = filepath.Join(l.BaseDir, path)
	}
	fh, err := os.Open(path) // #nosec G304 -- path declared in the operator's configuration
	if err != nil {
		return incomplete(s.File, fmt.Sprintf("cannot read %s: %v; usage unknown", s.File, err))
	}
	defer func() { _ = fh.Close() }()
	snap, err := usage.Decode(fh)
	if err != nil {
		return incomplete(s.File, fmt.Sprintf("%s: %v; usage unknown", s.File, err))
	}
	if note := stale(snap, s.MaxAge, l.Now); note != "" {
		return incomplete(s.File, note)
	}
	return snap, ""
}

// loadRemote fetches an OCI or HTTPS snapshot and checks its freshness.
func (l Loader) loadRemote(loc, maxAge string, fetch func(string) (usage.Snapshot, error)) (usage.Snapshot, string) {
	if fetch == nil {
		return incomplete(loc, "remote snapshot "+loc+" not fetched in this run (offline); usage unknown")
	}
	snap, err := fetch(loc)
	if err != nil {
		return incomplete(loc, fmt.Sprintf("cannot fetch %s: %v; usage unknown", loc, err))
	}
	if note := stale(snap, maxAge, l.Now); note != "" {
		return incomplete(loc, note)
	}
	return snap, ""
}

// futureSkew is the clock difference tolerated for a snapshot collected
// "in the future" (the same 5 minutes as the preflight clock check).
const futureSkew = 5 * time.Minute

// stale reports a snapshot older than maxAge (or DefaultMaxAge), or one
// collected in the future, which a wrong clock produced.
func stale(s usage.Snapshot, maxAge string, now time.Time) string {
	limit := DefaultMaxAge
	if maxAge != "" {
		d, err := units.ParseDuration(maxAge)
		if err != nil {
			return "invalid maxAge " + maxAge + "; usage unknown"
		}
		limit = d
	}
	if ahead := s.CollectedAt.Sub(now); ahead > futureSkew {
		return fmt.Sprintf("snapshot %s was collected %s in the future (clock skew); usage unknown", s.Source, ahead.Round(time.Second))
	}
	if age := now.Sub(s.CollectedAt); age > limit {
		return fmt.Sprintf("snapshot %s is %s old (maxAge %s); usage unknown", s.Source, age.Round(time.Second), limit)
	}
	return ""
}

// incomplete is the fail-closed placeholder for an unusable source.
func incomplete(source, note string) (usage.Snapshot, string) {
	return usage.Snapshot{Version: usage.SnapshotVersion, Source: source, Complete: false}, note
}
