package oci

import (
	"slices"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// Record is what a provider's own API knows about one manifest (GHCR
// package versions, DigitalOcean digests): its registry dates, tags and
// size. Zero fields are unknown.
type Record struct {
	Digest           core.Digest
	Created, Updated time.Time
	Tags             []core.Tag
	SizeBytes        int64
}

// Merge combines provider records with the manifest graph read through
// the Distribution API (ListManifestsFrom): structure (media type,
// children, subject, platform) from the graph; dates, tags and size from
// the records, which are the provider's authority. A record missing from
// the graph (deleted meanwhile) keeps what the record says; a graph
// manifest without a record stays listed so an index never loses sight
// of a child.
func Merge(records []Record, graph []core.Manifest) []core.Manifest {
	byDigest := make(map[core.Digest]core.Manifest, len(graph))
	for _, m := range graph {
		byDigest[m.Digest] = m
	}
	seen := map[core.Digest]bool{}
	out := make([]core.Manifest, 0, len(records)+len(graph))
	for _, r := range records {
		if seen[r.Digest] {
			continue
		}
		seen[r.Digest] = true
		m, ok := byDigest[r.Digest]
		if !ok {
			m = core.Manifest{Digest: r.Digest}
		}
		m.Created, m.Updated = r.Created, r.Updated
		if m.Updated.Before(m.Created) {
			m.Updated = m.Created
		}
		if r.SizeBytes > 0 && !m.IsIndex() {
			m.SizeBytes = r.SizeBytes
		}
		m.Tags = slices.Clone(r.Tags)
		slices.SortFunc(m.Tags, func(x, y core.Tag) int { return strings.Compare(x.Name, y.Name) })
		out = append(out, m)
	}
	for _, m := range graph {
		if !seen[m.Digest] {
			out = append(out, m)
		}
	}
	slices.SortFunc(out, func(x, y core.Manifest) int { return strings.Compare(string(x.Digest), string(y.Digest)) })
	return out
}
