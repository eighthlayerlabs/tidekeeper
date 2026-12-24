// Package core defines the domain model shared by every tidekeeper component:
// registry inventories, manifests, decisions and the reasons behind them.
package core

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// Digest identifies a manifest by content (e.g. "sha256:…").
type Digest string

// Tag is a mutable name pointing to a manifest. Providers that track per-tag
// timestamps fill Created/Updated; otherwise they mirror the manifest's.
type Tag struct {
	Name    string    `json:"name"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// Manifest is one image (or index, or other artifact) in a repository.
type Manifest struct {
	Digest       Digest            `json:"digest"`
	MediaType    string            `json:"mediaType,omitempty"`
	ArtifactType string            `json:"artifactType,omitempty"`
	Tags         []Tag             `json:"tags"`
	Created      time.Time         `json:"created"`
	Updated      time.Time         `json:"updated"`
	LastPulled   *time.Time        `json:"lastPulled,omitempty"`
	SizeBytes    int64             `json:"sizeBytes"`
	SizeIsBound  bool              `json:"sizeIsUpperBound,omitempty"`
	Children     []Digest          `json:"children,omitempty"`
	Subject      Digest            `json:"subject,omitempty"`
	Platform     string            `json:"platform,omitempty"`
	Annotations  map[string]string `json:"annotations,omitempty"`
	Immutable    bool              `json:"immutable,omitempty"`
}

// TagNames returns the manifest's tag names sorted for stable output.
func (m Manifest) TagNames() []string {
	names := make([]string, 0, len(m.Tags))
	for _, t := range m.Tags {
		names = append(names, t.Name)
	}
	slices.Sort(names)
	return names
}

// IsIndex reports whether the manifest references child manifests.
func (m Manifest) IsIndex() bool { return len(m.Children) > 0 }

// IsUntagged reports whether no tag points to the manifest.
func (m Manifest) IsUntagged() bool { return len(m.Tags) == 0 }

// Repository groups the manifests of one repository.
type Repository struct {
	Name      string     `json:"name"`
	Manifests []Manifest `json:"manifests"`
}

// Inventory is a point-in-time listing of one registry.
type Inventory struct {
	Registry     string       `json:"registry"`
	Repositories []Repository `json:"repositories"`
}

// UsageSnapshotArtifactType is the artifact type of the usage snapshots that
// `collect --publish` stores in a registry. They are never evaluated by
// rules, whatever artifactTypes says: deleting them would remove usage data.
const UsageSnapshotArtifactType = "application/vnd.tidekeeper.usage.snapshot.v1+json"

// imageMediaTypes are the manifest media types evaluated by default (ADR 0003).
var imageMediaTypes = []string{
	"application/vnd.oci.image.manifest.v1+json",
	"application/vnd.oci.image.index.v1+json",
	"application/vnd.docker.distribution.manifest.v2+json",
	"application/vnd.docker.distribution.manifest.list.v2+json",
}

// cosignTagRe is cosign's tag scheme for signatures, attestations and SBOMs.
var cosignTagRe = regexp.MustCompile(`^sha256-([0-9a-f]{64})\.(?:sig|att|sbom)$`)

// Referent returns the subject a referrer points to: its OCI subject, or
// the digest named by cosign's tag scheme when every tag follows it.
func (m Manifest) Referent() (Digest, bool) {
	if m.Subject != "" {
		return m.Subject, true
	}
	if len(m.Tags) == 0 {
		return "", false
	}
	var subject Digest
	for _, t := range m.Tags {
		g := cosignTagRe.FindStringSubmatch(t.Name)
		if g == nil || (subject != "" && subject != Digest("sha256:"+g[1])) {
			return "", false
		}
		subject = Digest("sha256:" + g[1])
	}
	return subject, true
}

// IsImage reports whether the manifest is a container image or image index, as
// opposed to a Helm chart, signature, SBOM or other artifact. An empty media
// type is treated as an image because several provider APIs omit it.
func (m Manifest) IsImage() bool {
	if m.ArtifactType != "" || m.Subject != "" {
		return false
	}
	return m.MediaType == "" || slices.Contains(imageMediaTypes, strings.ToLower(m.MediaType))
}

// SortNewestFirst orders manifests by creation time descending; equal times are
// ordered by digest so the result never depends on input order (this fixes the
// legacy same-second collision bug).
func SortNewestFirst(ms []Manifest) {
	slices.SortStableFunc(ms, func(a, b Manifest) int {
		if c := b.Created.Compare(a.Created); c != 0 {
			return c
		}
		return strings.Compare(string(a.Digest), string(b.Digest))
	})
}
