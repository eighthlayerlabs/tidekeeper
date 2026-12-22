// Package sources loads the usage snapshots declared by each registry's
// usageSources (ADR 0003). Any source that cannot be read, is stale or is not
// implemented yet yields an incomplete snapshot, so the decision engine fails
// closed (unknown-usage) for that registry.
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

// DefaultMaxAge applies to snapshot sources without maxAge.
const DefaultMaxAge = 24 * time.Hour

// Loader resolves usage per registry.
type Loader struct {
	File    *config.File
	BaseDir string           // directory of the configuration file
	Now     time.Time        // reference time for freshness
	Extra   []usage.Snapshot // snapshots given on the command line, applied to every registry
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
		s, note := l.load(src)
		if note != "" {
			notes = append(notes, fmt.Sprintf("usageSources[%d]: %s", i, note))
		}
		snaps = append(snaps, s)
	}
	return Result{Index: usage.NewIndex(snaps...), Notes: notes}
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
	case src.Snapshot != nil:
		return incomplete("snapshot", "https and oci snapshot sources are not available yet (planned for F7); usage unknown")
	case src.Kubernetes != nil:
		return incomplete("kubernetes", "the Kubernetes collector is not available yet (planned for F7); usage unknown")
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

// stale reports a snapshot older than maxAge (or DefaultMaxAge).
func stale(s usage.Snapshot, maxAge string, now time.Time) string {
	limit := DefaultMaxAge
	if maxAge != "" {
		d, err := units.ParseDuration(maxAge)
		if err != nil {
			return "invalid maxAge " + maxAge + "; usage unknown"
		}
		limit = d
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
