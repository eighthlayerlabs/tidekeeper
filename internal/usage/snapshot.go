// Package usage defines the usage snapshot consumed by the decision engine
// (ADR 0003) and the index used to look up whether a digest is in use.
// Collectors (Kubernetes, external sources) live elsewhere and only produce
// snapshots.
package usage

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// SnapshotVersion is the snapshot schema version this binary understands.
const SnapshotVersion = 1

// Snapshot is the serializable usage of one source (a cluster or an external system).
type Snapshot struct {
	Version     int          `json:"version"`
	Source      string       `json:"source"`
	CollectedAt time.Time    `json:"collectedAt"`
	Complete    bool         `json:"complete"`
	References  []Use        `json:"references"`
	Unresolved  []Unresolved `json:"unresolved,omitempty"`
}

// Use is one workload container referencing an image resolved to a digest.
type Use struct {
	Registry   string        `json:"registry"`
	Repository string        `json:"repository"`
	Digest     core.Digest   `json:"digest"`
	Tag        string        `json:"tag,omitempty"`
	Workload   core.UsageRef `json:"workload"`
}

// Unresolved is a reference by tag that could not be resolved to a digest. It
// blocks its whole repository (ADR 0024).
type Unresolved struct {
	Registry   string        `json:"registry"`
	Repository string        `json:"repository"`
	Tag        string        `json:"tag"`
	Workload   core.UsageRef `json:"workload"`
	Reason     string        `json:"reason"`
}

// Decode reads and validates one snapshot.
func Decode(r io.Reader) (Snapshot, error) {
	var s Snapshot
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Snapshot{}, fmt.Errorf("decode usage snapshot: %w", err)
	}
	if s.Version != SnapshotVersion {
		return Snapshot{}, fmt.Errorf("usage snapshot version %d not supported (want %d)", s.Version, SnapshotVersion)
	}
	return s, nil
}

type repoKey struct{ registry, repository string }

type digestKey struct {
	repoKey
	digest core.Digest
}

// Index answers usage questions across many snapshots.
type Index struct {
	uses       map[digestKey][]core.UsageRef
	unresolved map[repoKey][]Unresolved
	incomplete []string
}

// NewIndex builds an index; registry names are normalised.
func NewIndex(snaps ...Snapshot) *Index {
	idx := &Index{uses: map[digestKey][]core.UsageRef{}, unresolved: map[repoKey][]Unresolved{}}
	for _, s := range snaps {
		if !s.Complete {
			idx.incomplete = append(idx.incomplete, s.Source)
		}
		for _, u := range s.References {
			k := digestKey{repoKey{NormalizeRegistry(u.Registry), u.Repository}, u.Digest}
			idx.uses[k] = append(idx.uses[k], u.Workload)
		}
		for _, u := range s.Unresolved {
			k := repoKey{NormalizeRegistry(u.Registry), u.Repository}
			idx.unresolved[k] = append(idx.unresolved[k], u)
		}
	}
	slices.Sort(idx.incomplete)
	return idx
}

// Uses returns the workloads using a digest, sorted for stable output.
func (i *Index) Uses(registry, repository string, d core.Digest) []core.UsageRef {
	refs := slices.Clone(i.uses[digestKey{repoKey{NormalizeRegistry(registry), repository}, d}])
	slices.SortFunc(refs, compareRefs)
	return slices.Compact(refs)
}

// Unresolved returns the unresolved references that block a repository.
func (i *Index) Unresolved(registry, repository string) []Unresolved {
	return i.unresolved[repoKey{NormalizeRegistry(registry), repository}]
}

// Incomplete lists sources whose snapshot is marked incomplete: every
// registry they feed must fail closed.
func (i *Index) Incomplete() []string { return i.incomplete }

func compareRefs(a, b core.UsageRef) int {
	for _, c := range [][2]string{{a.Cluster, b.Cluster}, {a.Namespace, b.Namespace}, {a.Kind, b.Kind}, {a.Name, b.Name}, {a.Container, b.Container}} {
		if c[0] != c[1] {
			if c[0] < c[1] {
				return -1
			}
			return 1
		}
	}
	return 0
}
