package digitalocean

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

// Delete removes a manifest and its tags (DELETE .../digests/{digest}).
// Space comes back only with DigitalOcean's garbage collection, which
// tidekeeper never starts. An absent manifest is a no-op; an absent
// repository is an error.
func (a *Adapter) Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error) {
	if err := godigest.Digest(digest).Validate(); err != nil {
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, err)
	}
	return a.remove(ctx, repo, "/digests/"+string(digest), providers.Deleted)
}

// Untag removes one tag and keeps the manifest (DELETE .../tags/{tag}).
// DigitalOcean's "untagged manifests" garbage collection would later
// delete it.
func (a *Adapter) Untag(ctx context.Context, repo, tag string) (providers.Outcome, error) {
	if !oci.ValidTag(tag) {
		return "", fmt.Errorf("untag %s:%s: invalid tag", repo, tag)
	}
	return a.remove(ctx, repo, "/tags/"+url.PathEscape(tag), providers.Untagged)
}

// remove is the only DELETE the adapter sends, always below a repository
// and always to a digest or a tag.
func (a *Adapter) remove(ctx context.Context, repo, sub string, done providers.Outcome) (providers.Outcome, error) {
	path, err := repoPath(repo)
	if err != nil {
		return "", err
	}
	u, err := a.url(path+sub, nil)
	if err != nil {
		return "", err
	}
	resp, err := a.client.Do(ctx, http.MethodDelete, u, nil)
	if errors.Is(err, rest.ErrNotFound) {
		return providers.AbsentOrMissingRepository(ctx, a, repo)
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	return done, nil
}

// Endpoint implements providers.Prober.
func (a *Adapter) Endpoint() providers.Endpoint { return a.reg.Endpoint() }

// Ping implements providers.Prober (GET /v2/registries) and returns the
// API's Date.
func (a *Adapter) Ping(ctx context.Context) (time.Time, error) {
	u, err := a.url("/v2/registries", nil)
	if err != nil {
		return time.Time{}, err
	}
	resp, err := a.client.Do(ctx, http.MethodGet, u, nil)
	if err != nil {
		return time.Time{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	d, _ := http.ParseTime(resp.Header.Get("Date"))
	return d, nil
}

// RepositoryExists implements providers.Prober (first page of tags).
func (a *Adapter) RepositoryExists(ctx context.Context, repo string) (bool, error) {
	path, err := repoPath(repo)
	if err != nil {
		return false, err
	}
	u, err := a.url(path+"/tags", url.Values{"per_page": {"1"}})
	if err != nil {
		return false, err
	}
	var page struct{}
	err = a.client.GetJSON(ctx, u, &page)
	if errors.Is(err, rest.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// DeletePermission implements providers.Prober. DigitalOcean exposes no
// token scopes: a token that can read is "unverifiable"
// (docs/providers/digitalocean.md §7). Whether the repository exists is
// preflight's separate repository check.
func (a *Adapter) DeletePermission(ctx context.Context, repo string) (providers.Permission, string, error) {
	if _, err := a.RepositoryExists(ctx, repo); err != nil {
		if errors.Is(err, providers.ErrDenied) {
			return providers.PermissionDenied, "the token cannot read the registry (registry:read)", nil
		}
		return "", "", err
	}
	return providers.PermissionUnverifiable, "DigitalOcean does not expose token scopes; registry:delete cannot be checked", nil
}

// ResolveTag implements providers.TagResolver.
func (a *Adapter) ResolveTag(ctx context.Context, repo, tag string) (core.Digest, error) {
	return a.reg.ResolveTag(ctx, repo, tag)
}

// ManifestExists implements providers.TagResolver through the Distribution API.
func (a *Adapter) ManifestExists(ctx context.Context, repo string, digest core.Digest) (bool, error) {
	return a.reg.ManifestExists(ctx, repo, digest)
}

// PushArtifact implements providers.ArtifactStore (needs read-write
// registry credentials).
func (a *Adapter) PushArtifact(ctx context.Context, repo, tag, mediaType string, data []byte) (core.Digest, error) {
	return a.reg.PushArtifact(ctx, repo, tag, mediaType, data)
}

// FetchArtifact implements providers.ArtifactStore.
func (a *Adapter) FetchArtifact(ctx context.Context, repo, tag, mediaType string, maxBytes int64) ([]byte, core.Digest, error) {
	return a.reg.FetchArtifact(ctx, repo, tag, mediaType, maxBytes)
}
