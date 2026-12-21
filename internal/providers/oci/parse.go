package oci

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// Media types the adapter understands (OCI image spec v1.1 and Docker v2.2).
const (
	mtDockerManifest = "application/vnd.docker.distribution.manifest.v2+json"
	mtDockerList     = "application/vnd.docker.distribution.manifest.list.v2+json"
	mtDockerConfig   = "application/vnd.docker.container.image.v1+json"
)

// unknownArtifactType marks manifests whose config has no media type (invalid
// per the image spec). Being an artifact type, it keeps them out of the
// default image-only evaluation instead of guessing that they are images.
const unknownArtifactType = "application/vnd.tidekeeper.unknown-config"

// annotationCreated is the OCI pre-defined build date annotation.
const annotationCreated = "org.opencontainers.image.created"

// referrersTagRe matches the referrers tag schema ("<alg>-<hex>"): those tags
// index signatures and SBOMs and are never listed as images (docs/providers/oci.md §3).
var referrersTagRe = regexp.MustCompile(`^(?:sha256-[0-9a-f]{64}|sha512-[0-9a-f]{128})$`)

// isReferrersTag reports whether the tag belongs to the referrers tag schema.
func isReferrersTag(tag string) bool { return referrersTagRe.MatchString(tag) }

// rawManifest is the union of image manifests and indexes.
type rawManifest struct {
	MediaType    string               `json:"mediaType"`
	ArtifactType string               `json:"artifactType"`
	Config       *ocispec.Descriptor  `json:"config"`
	Layers       []ocispec.Descriptor `json:"layers"`
	Manifests    []ocispec.Descriptor `json:"manifests"`
	Subject      *ocispec.Descriptor  `json:"subject"`
	Annotations  map[string]string    `json:"annotations"`
}

// parsed is one fetched manifest before index aggregation.
type parsed struct {
	m        core.Manifest
	children []ocispec.Descriptor // index entries, in document order
	config   *ocispec.Descriptor  // image config to fetch for dates and platform
}

// isIndexType reports whether a media type is an index / manifest list.
func isIndexType(mt string) bool {
	return mt == ocispec.MediaTypeImageIndex || mt == mtDockerList
}

// isImageConfig reports whether a config media type is a container image config.
func isImageConfig(mt string) bool {
	return mt == ocispec.MediaTypeImageConfig || mt == mtDockerConfig
}

// parseManifest decodes a manifest fetched for desc. The Content-Type
// (desc.MediaType) wins over the body's mediaType, which is optional.
func parseManifest(desc ocispec.Descriptor, body []byte) (parsed, error) {
	var raw rawManifest
	if err := json.Unmarshal(body, &raw); err != nil {
		return parsed{}, fmt.Errorf("manifest %s: %w", desc.Digest, err)
	}
	p := parsed{m: header(desc, raw)}
	if isIndexType(p.m.MediaType) || (p.m.MediaType == "" && len(raw.Manifests) > 0) {
		p.children = raw.Manifests
		return p, nil
	}
	if raw.Config == nil {
		return parsed{}, fmt.Errorf("manifest %s: neither an image manifest nor an index", desc.Digest)
	}
	imageParts(&p, *raw.Config, raw.Layers)
	return p, nil
}

// header fills the fields shared by images and indexes.
func header(desc ocispec.Descriptor, raw rawManifest) core.Manifest {
	mt := desc.MediaType
	if mt == "" {
		mt = raw.MediaType
	}
	m := core.Manifest{
		Digest: core.Digest(desc.Digest.String()), MediaType: mt, ArtifactType: raw.ArtifactType,
		Annotations: raw.Annotations, Created: buildTime(raw.Annotations[annotationCreated]),
	}
	if raw.Subject != nil {
		m.Subject = core.Digest(raw.Subject.Digest.String())
	}
	return m
}

// imageParts sets size, artifact type and the config to read for an image manifest.
func imageParts(p *parsed, config ocispec.Descriptor, layers []ocispec.Descriptor) {
	p.m.SizeBytes = config.Size + sumSizes(layers)
	if !isImageConfig(config.MediaType) {
		switch {
		case p.m.ArtifactType != "":
		case config.MediaType == "":
			p.m.ArtifactType = unknownArtifactType
		default:
			// OCI image spec: without artifactType, the config media type is the artifact type.
			p.m.ArtifactType = config.MediaType
		}
		return
	}
	p.config = &config
}

func sumSizes(ds []ocispec.Descriptor) int64 {
	var n int64
	for _, d := range ds {
		n += d.Size
	}
	return n
}

// imageConfig holds the config fields the adapter reads.
type imageConfig struct {
	Created      string `json:"created"`
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	Variant      string `json:"variant"`
}

// applyConfig fills creation time (when the annotation did not) and platform
// from an image config blob.
func applyConfig(m *core.Manifest, body []byte) error {
	var c imageConfig
	if err := json.Unmarshal(body, &c); err != nil {
		return fmt.Errorf("image config of %s: %w", m.Digest, err)
	}
	if m.Created.IsZero() {
		m.Created = buildTime(c.Created)
	}
	if m.Platform == "" {
		m.Platform = platform(c.OS, c.Architecture, c.Variant)
	}
	return nil
}

// buildTime parses a builder-provided RFC 3339 date. Missing, invalid and
// epoch dates (reproducible builds set 1970-01-01) are unknown: the zero
// time, which date rules and minAge treat conservatively.
func buildTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Unix() <= 0 {
		return time.Time{}
	}
	return t.UTC()
}

func platform(os, arch, variant string) string {
	if os == "" || arch == "" {
		return ""
	}
	p := os + "/" + arch
	if variant != "" {
		p += "/" + variant
	}
	return p
}

func descPlatform(d ocispec.Descriptor) string {
	if d.Platform == nil {
		return ""
	}
	return platform(d.Platform.OS, d.Platform.Architecture, d.Platform.Variant)
}

// finishIndexes sets children, size and creation time of every index from its
// resolved children. Sizes are upper bounds (layers may be shared, ADR 0018);
// creation time is the annotation when present, otherwise the newest child.
func finishIndexes(byDigest map[core.Digest]*parsed) {
	for _, p := range byDigest {
		if p.children == nil && !isIndexType(p.m.MediaType) {
			continue
		}
		p.m.SizeIsBound = true
		var newest time.Time
		for _, c := range p.children {
			d := core.Digest(c.Digest.String())
			p.m.Children = append(p.m.Children, d)
			child, ok := byDigest[d]
			if !ok {
				p.m.SizeBytes += c.Size // missing child: count the descriptor size
				continue
			}
			p.m.SizeBytes += child.m.SizeBytes
			if child.m.Created.After(newest) {
				newest = child.m.Created
			}
		}
		if p.m.Created.IsZero() {
			p.m.Created = newest
		}
	}
}

// assemble returns the manifests sorted by digest with tags attached; tag and
// update times mirror the creation time (OCI registries record neither).
func assemble(byDigest map[core.Digest]*parsed, tags map[core.Digest][]string) []core.Manifest {
	out := make([]core.Manifest, 0, len(byDigest))
	for d, p := range byDigest {
		m := p.m
		m.Updated = m.Created
		names := slices.Clone(tags[d])
		slices.Sort(names)
		for _, n := range names {
			m.Tags = append(m.Tags, core.Tag{Name: n, Created: m.Created, Updated: m.Created})
		}
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b core.Manifest) int { return strings.Compare(string(a.Digest), string(b.Digest)) })
	return out
}
