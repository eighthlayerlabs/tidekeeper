package dockerhub

import (
	"context"
	"errors"
	"fmt"
	"time"

	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

// Delete deletes a manifest by digest through the registry API. Docker Hub
// refuses (403) a manifest still referenced by a tag or an index, and may
// answer 500 while it finishes the deletion in the background; after any
// failure the manifest is looked up again (HEAD) and a manifest that is
// gone counts as deleted. Deletion is permanent: Hub has no restore.
func (a *Adapter) Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error) {
	if err := godigest.Digest(digest).Validate(); err != nil {
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, err)
	}
	out, err := a.reg.Delete(ctx, repo, digest)
	if err == nil {
		return out, nil
	}
	if errors.Is(err, providers.ErrRepositoryNotFound) {
		return "", err // HEAD would not find the manifest either: not a deletion
	}
	if _, exists, herr := a.reg.Head(ctx, repo, string(digest)); herr == nil && !exists {
		return providers.Deleted, nil
	}
	if errors.Is(err, providers.ErrDenied) {
		return "", fmt.Errorf("%w (Docker Hub refuses to delete a manifest still referenced by a tag or an index, or the token lacks delete scope)", err)
	}
	return "", err
}

// Untag is not available: the Hub API publishes no tag DELETE route
// (docs/providers/dockerhub.md §4, open question 1).
func (a *Adapter) Untag(_ context.Context, repo, tag string) (providers.Outcome, error) {
	if !oci.ValidTag(tag) {
		return "", fmt.Errorf("untag %s:%s: invalid tag", repo, tag)
	}
	return "", fmt.Errorf("untag %s:%s: Docker Hub has no documented untag: %w", repo, tag, providers.ErrUnsupported)
}

// Endpoint implements providers.Prober (the registry host).
func (a *Adapter) Endpoint() providers.Endpoint { return a.reg.Endpoint() }

// Ping implements providers.Prober with the Hub token exchange, which
// checks the credentials and returns Hub's Date.
func (a *Adapter) Ping(ctx context.Context) (time.Time, error) {
	d, _, err := a.exchange(ctx)
	return d, err
}

// RepositoryExists implements providers.Prober.
func (a *Adapter) RepositoryExists(ctx context.Context, repo string) (bool, error) {
	_, err := a.getRepository(ctx, repo)
	if errors.Is(err, providers.ErrRepositoryNotFound) {
		return false, nil
	}
	return err == nil, err
}

// DeletePermission implements providers.Prober from the repository's
// permissions for the caller. Hub reports read, write and admin but no
// delete flag, and the token's scopes are not readable, so write or admin
// is "unverifiable" and neither is "denied" (docs/providers/dockerhub.md §7).
func (a *Adapter) DeletePermission(ctx context.Context, repo string) (providers.Permission, string, error) {
	r, err := a.getRepository(ctx, repo)
	if err != nil {
		return "", "", err
	}
	if !r.Permissions.Write && !r.Permissions.Admin {
		return providers.PermissionDenied, "Docker Hub reports neither write nor admin on the repository", nil
	}
	return providers.PermissionUnverifiable, "Docker Hub exposes no delete permission; write/admin present, token scopes unknown", nil
}

// ResolveTag implements providers.TagResolver (HEAD).
func (a *Adapter) ResolveTag(ctx context.Context, repo, tag string) (core.Digest, error) {
	return a.reg.ResolveTag(ctx, repo, tag)
}

// ManifestExists implements providers.TagResolver through the Distribution API.
func (a *Adapter) ManifestExists(ctx context.Context, repo string, digest core.Digest) (bool, error) {
	return a.reg.ManifestExists(ctx, repo, digest)
}

// PushArtifact implements providers.ArtifactStore.
func (a *Adapter) PushArtifact(ctx context.Context, repo, tag, mediaType string, data []byte) (core.Digest, error) {
	return a.reg.PushArtifact(ctx, repo, tag, mediaType, data)
}

// FetchArtifact implements providers.ArtifactStore. It GETs the snapshot,
// which Docker Hub counts as a pull of that repository only.
func (a *Adapter) FetchArtifact(ctx context.Context, repo, tag, mediaType string, maxBytes int64) ([]byte, core.Digest, error) {
	return a.reg.FetchArtifact(ctx, repo, tag, mediaType, maxBytes)
}
