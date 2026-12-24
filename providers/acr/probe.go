package acr

import (
	"context"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

var _ providers.Prober = (*Adapter)(nil)

// Preflight checks go through the Distribution API, which ACR implements.
// The delete permission is read from the ACR access token's access claim;
// whether ACR returns the intersection of requested and granted actions is
// unverified (docs/providers/acr.md §7), so a denial is reported as such but
// a grant is only as reliable as that claim.

// Endpoint implements providers.Prober.
func (a *Adapter) Endpoint() providers.Endpoint { return a.reg.Endpoint() }

// Ping implements providers.Prober.
func (a *Adapter) Ping(ctx context.Context) (time.Time, error) { return a.reg.Ping(ctx) }

// RepositoryExists implements providers.Prober.
func (a *Adapter) RepositoryExists(ctx context.Context, repo string) (bool, error) {
	return a.reg.RepositoryExists(ctx, repo)
}

// DeletePermission implements providers.Prober.
func (a *Adapter) DeletePermission(ctx context.Context, repo string) (providers.Permission, string, error) {
	return a.reg.DeletePermission(ctx, repo)
}

var _ providers.TagResolver = (*Adapter)(nil)

// ResolveTag implements providers.TagResolver through the Distribution API.
func (a *Adapter) ResolveTag(ctx context.Context, repo, tag string) (core.Digest, error) {
	return a.reg.ResolveTag(ctx, repo, tag)
}

// ManifestExists implements providers.TagResolver through the Distribution API.
func (a *Adapter) ManifestExists(ctx context.Context, repo string, digest core.Digest) (bool, error) {
	return a.reg.ManifestExists(ctx, repo, digest)
}

var _ providers.ArtifactStore = (*Adapter)(nil)

// PushArtifact implements providers.ArtifactStore through the Distribution API.
func (a *Adapter) PushArtifact(ctx context.Context, repo, tag, mediaType string, data []byte) (core.Digest, error) {
	return a.reg.PushArtifact(ctx, repo, tag, mediaType, data)
}

// FetchArtifact implements providers.ArtifactStore through the Distribution API.
func (a *Adapter) FetchArtifact(ctx context.Context, repo, tag, mediaType string, maxBytes int64) ([]byte, core.Digest, error) {
	return a.reg.FetchArtifact(ctx, repo, tag, mediaType, maxBytes)
}
