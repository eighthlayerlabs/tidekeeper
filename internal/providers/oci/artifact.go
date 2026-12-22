package oci

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	digest "github.com/opencontainers/go-digest"
	specs "github.com/opencontainers/image-spec/specs-go"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/content"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

var _ providers.ArtifactStore = (*Adapter)(nil)

// PushArtifact uploads data as the single layer of an OCI artifact whose
// artifactType is mediaType (empty config, OCI image spec v1.1 artifact
// guidance) and tags it.
func (a *Adapter) PushArtifact(ctx context.Context, repo, tag, mediaType string, data []byte) (core.Digest, error) {
	if !tagRe.MatchString(tag) {
		return "", fmt.Errorf("push %s:%s: invalid tag", repo, tag)
	}
	r, err := a.repository(repo)
	if err != nil {
		return "", err
	}
	layer := ocispec.Descriptor{MediaType: mediaType, Digest: digest.FromBytes(data), Size: int64(len(data))}
	empty := ocispec.DescriptorEmptyJSON
	for _, b := range []struct {
		d    ocispec.Descriptor
		data []byte
	}{{layer, data}, {empty, empty.Data}} {
		if ok, err := r.Exists(ctx, b.d); err == nil && ok {
			continue
		}
		if err := r.Push(ctx, b.d, bytes.NewReader(b.data)); err != nil {
			return "", fmt.Errorf("push %s blob: %w", repo, classify(err))
		}
	}
	m := ocispec.Manifest{
		Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: ocispec.MediaTypeImageManifest,
		ArtifactType: mediaType, Config: empty, Layers: []ocispec.Descriptor{layer},
	}
	body, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	desc := ocispec.Descriptor{MediaType: ocispec.MediaTypeImageManifest, Digest: digest.FromBytes(body), Size: int64(len(body))}
	if err := r.PushReference(ctx, desc, bytes.NewReader(body), tag); err != nil {
		return "", fmt.Errorf("push %s:%s: %w", repo, tag, classify(err))
	}
	return core.Digest(desc.Digest.String()), nil
}

// FetchArtifact resolves repo:tag, checks the artifact type and returns its
// only layer, verified against its digest and bounded by maxBytes.
func (a *Adapter) FetchArtifact(ctx context.Context, repo, tag, mediaType string, maxBytes int64) ([]byte, core.Digest, error) {
	r, err := a.repository(repo)
	if err != nil {
		return nil, "", err
	}
	desc, err := r.Resolve(ctx, tag)
	if err != nil {
		return nil, "", fmt.Errorf("resolve %s:%s: %w", repo, tag, classify(err))
	}
	body, err := content.FetchAll(ctx, r.Manifests(), desc)
	if err != nil {
		return nil, "", fmt.Errorf("fetch %s:%s: %w", repo, tag, classify(err))
	}
	var m ocispec.Manifest
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, "", fmt.Errorf("%s:%s: invalid manifest: %w", repo, tag, err)
	}
	if m.ArtifactType != mediaType || len(m.Layers) != 1 || m.Layers[0].MediaType != mediaType {
		return nil, "", fmt.Errorf("%s:%s is not a %s artifact", repo, tag, mediaType)
	}
	if m.Layers[0].Size > maxBytes {
		return nil, "", fmt.Errorf("%s:%s: artifact of %d bytes exceeds %d", repo, tag, m.Layers[0].Size, maxBytes)
	}
	data, err := content.FetchAll(ctx, r.Blobs(), m.Layers[0])
	if err != nil {
		return nil, "", fmt.Errorf("fetch %s:%s blob: %w", repo, tag, classify(err))
	}
	return data, core.Digest(desc.Digest.String()), nil
}
