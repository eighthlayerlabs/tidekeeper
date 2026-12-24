// Package seed pushes small synthetic images, multi-arch indexes and
// referrers into a local test registry. It is used by the integration tests
// and `make run-local`; it is never linked into a tidekeeper binary.
package seed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	digest "github.com/opencontainers/go-digest"
	specs "github.com/opencontainers/image-spec/specs-go"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/registry/remote"
	"oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/retry"
)

// Pusher writes to a plain-HTTP test registry: registry:3 (anonymous) or
// the local Harbor (basic credentials).
type Pusher struct {
	Endpoint           string // host:port
	Username, Password string // empty: anonymous
}

// Platform is an os/architecture pair for index entries.
type Platform struct{ OS, Arch string }

func (p Pusher) repo(name string) (*remote.Repository, error) {
	r, err := remote.NewRepository(p.Endpoint + "/" + name)
	if err != nil {
		return nil, err
	}
	r.PlainHTTP = true
	r.Client = retry.DefaultClient
	if p.Username != "" {
		r.Client = &auth.Client{
			Client:     retry.DefaultClient,
			Credential: auth.StaticCredential(p.Endpoint, auth.Credential{Username: p.Username, Password: p.Password}),
		}
	}
	return r, nil
}

// Image pushes a one-layer image whose config records created (zero: no
// "created" field) and platform, and applies the tags. layer makes the
// content, and therefore the digest, unique.
func (p Pusher) Image(ctx context.Context, repo string, created time.Time, pl Platform, layer string, tags ...string) (ocispec.Descriptor, error) {
	r, err := p.repo(repo)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	cfg := ocispec.Image{Platform: ocispec.Platform{OS: pl.OS, Architecture: pl.Arch}, RootFS: ocispec.RootFS{Type: "layers"}}
	if !created.IsZero() {
		cfg.Created = &created
	}
	cfgDesc, err := pushJSON(ctx, r, ocispec.MediaTypeImageConfig, cfg)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	layerDesc, err := pushBytes(ctx, r, ocispec.MediaTypeImageLayer, []byte(layer))
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	m := ocispec.Manifest{
		Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: ocispec.MediaTypeImageManifest,
		Config: cfgDesc, Layers: []ocispec.Descriptor{layerDesc},
	}
	return pushManifest(ctx, r, ocispec.MediaTypeImageManifest, m, tags)
}

// Index pushes an image index over children (already pushed, untagged or not).
func (p Pusher) Index(ctx context.Context, repo string, children []ocispec.Descriptor, pls []Platform, tags ...string) (ocispec.Descriptor, error) {
	r, err := p.repo(repo)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	idx := ocispec.Index{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: ocispec.MediaTypeImageIndex}
	for i, c := range children {
		c.Platform = &ocispec.Platform{OS: pls[i].OS, Architecture: pls[i].Arch}
		idx.Manifests = append(idx.Manifests, c)
	}
	return pushManifest(ctx, r, ocispec.MediaTypeImageIndex, idx, tags)
}

// Referrer pushes an artifact (e.g. a signature) whose subject is subject.
// On registries without the referrers API, oras-go maintains the
// "sha256-<hex>" tag-schema index.
func (p Pusher) Referrer(ctx context.Context, repo string, subject ocispec.Descriptor, artifactType string) (ocispec.Descriptor, error) {
	return p.ReferrerAt(ctx, repo, subject, artifactType, time.Time{})
}

// ReferrerAt is Referrer with an org.opencontainers.image.created
// annotation (none when created is zero) and a content unique to it.
func (p Pusher) ReferrerAt(ctx context.Context, repo string, subject ocispec.Descriptor, artifactType string, created time.Time) (ocispec.Descriptor, error) {
	r, err := p.repo(repo)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	empty, err := pushBytes(ctx, r, ocispec.MediaTypeEmptyJSON, ocispec.DescriptorEmptyJSON.Data)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	m := ocispec.Manifest{
		Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: ocispec.MediaTypeImageManifest,
		ArtifactType: artifactType, Config: empty, Layers: []ocispec.Descriptor{empty}, Subject: &subject,
	}
	if !created.IsZero() {
		m.Annotations = map[string]string{ocispec.AnnotationCreated: created.UTC().Format(time.RFC3339)}
	}
	return pushManifest(ctx, r, ocispec.MediaTypeImageManifest, m, nil)
}

func pushJSON(ctx context.Context, r *remote.Repository, mediaType string, v any) (ocispec.Descriptor, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	return pushBytes(ctx, r, mediaType, b)
}

func pushBytes(ctx context.Context, r *remote.Repository, mediaType string, b []byte) (ocispec.Descriptor, error) {
	d := ocispec.Descriptor{MediaType: mediaType, Digest: digest.FromBytes(b), Size: int64(len(b))}
	if ok, err := r.Exists(ctx, d); err == nil && ok {
		return d, nil
	}
	if err := r.Push(ctx, d, bytes.NewReader(b)); err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("push blob %s: %w", d.Digest, err)
	}
	return d, nil
}

func pushManifest(ctx context.Context, r *remote.Repository, mediaType string, v any, tags []string) (ocispec.Descriptor, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return ocispec.Descriptor{}, err
	}
	d := ocispec.Descriptor{MediaType: mediaType, Digest: digest.FromBytes(b), Size: int64(len(b))}
	if err := r.Manifests().Push(ctx, d, bytes.NewReader(b)); err != nil {
		return ocispec.Descriptor{}, fmt.Errorf("push manifest: %w", err)
	}
	for _, t := range tags {
		if err := r.Tag(ctx, d, t); err != nil {
			return ocispec.Descriptor{}, fmt.Errorf("tag %s: %w", t, err)
		}
	}
	return d, nil
}
