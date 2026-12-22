package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/collector"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/snapshots"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/fieldpath"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// defaultLastSnapshotMaxAge bounds a reused snapshot without maxAge.
const defaultLastSnapshotMaxAge = time.Hour

// ReusedError is returned with a complete snapshot when a cluster could not
// be read and its last snapshot was reused (ADR 0003): usage is known, but
// the run must warn.
type ReusedError struct {
	Cause       error
	CollectedAt time.Time
	MaxAge      time.Duration
}

func (e *ReusedError) Error() string {
	return fmt.Sprintf("%v; reusing the last snapshot collected at %s (lastSnapshot, maxAge %s)", e.Cause, e.CollectedAt.Format(time.RFC3339), e.MaxAge)
}

func (e *ReusedError) Unwrap() error { return e.Cause }

// extraKinds parses a cluster's extraWorkloadKinds (validated in phase 3).
func extraKinds(cl config.Cluster) ([]collector.ExtraKind, error) {
	var out []collector.ExtraKind
	for _, k := range cl.ExtraWorkloadKinds {
		e := collector.ExtraKind{Kind: k.Kind, Group: k.Group, Version: k.Version, Resource: k.Resource, AllowEmpty: k.AllowEmpty}
		for _, list := range []struct {
			src []string
			dst *[]fieldpath.Path
		}{{k.PodSpecPaths, &e.PodSpecs}, {k.ImagePaths, &e.Images}} {
			for _, s := range list.src {
				p, err := fieldpath.Parse(s)
				if err != nil {
					return nil, fmt.Errorf("extraWorkloadKinds %s: %w", k.Kind, err)
				}
				*list.dst = append(*list.dst, p)
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// saveLast keeps a complete snapshot for later reuse; failures only warn.
func (u *usageCollector) saveLast(cl config.Cluster, snap usage.Snapshot) {
	ls := cl.LastSnapshot
	if ls == nil || !snap.Complete {
		return
	}
	var err error
	switch {
	case ls.File != "":
		err = writeFileAtomic(u.path(ls.File), snap)
	default:
		err = u.publishOCI(ls.OCI, snap)
	}
	if err != nil {
		u.log.Warn("cannot store the last snapshot; it will not be available for reuse", "cluster", cl.Name, "error.message", err.Error())
	}
}

// loadLast returns the stored snapshot when it is complete and fresh.
func (u *usageCollector) loadLast(cl config.Cluster) (usage.Snapshot, time.Duration, error) {
	ls := cl.LastSnapshot
	maxAge := defaultLastSnapshotMaxAge
	if ls.MaxAge != "" {
		d, err := units.ParseDuration(ls.MaxAge)
		if err != nil {
			return usage.Snapshot{}, 0, err
		}
		maxAge = d
	}
	var snap usage.Snapshot
	var err error
	if ls.File != "" {
		snap, err = readSnapshotFile(u.path(ls.File))
	} else {
		snap, err = u.FetchOCI(ls.OCI)
	}
	switch {
	case err != nil:
		return usage.Snapshot{}, 0, fmt.Errorf("no reusable last snapshot: %w", err)
	case !snap.Complete || snap.Source != cl.Name:
		return usage.Snapshot{}, 0, fmt.Errorf("the last snapshot is incomplete or belongs to another cluster")
	case u.now.Sub(snap.CollectedAt) > maxAge:
		return usage.Snapshot{}, 0, fmt.Errorf("the last snapshot is %s old (maxAge %s)", u.now.Sub(snap.CollectedAt).Round(time.Second), maxAge)
	}
	return snap, maxAge, nil
}

func (u *usageCollector) path(p string) string {
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(u.baseDir, p)
}

func (u *usageCollector) publishOCI(ref string, snap usage.Snapshot) error {
	r, err := snapshots.ParseRef(ref)
	if err != nil {
		return err
	}
	store, err := u.resolver.store(r.Host)
	if err != nil {
		return err
	}
	_, err = snapshots.Publish(u.ctx, store, r, snap)
	return err
}

// writeFileAtomic writes the snapshot with mode 0600 through a rename.
func writeFileAtomic(path string, snap usage.Snapshot) error {
	data, err := snapshots.Encode(snap)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tidekeeper-snapshot-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func readSnapshotFile(path string) (usage.Snapshot, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path declared in the operator's configuration
	if err != nil {
		return usage.Snapshot{}, err
	}
	return usage.Decode(bytes.NewReader(data))
}
