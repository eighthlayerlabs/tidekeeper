package ghcr

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

// Delete deletes the package version holding the digest, and with it every
// tag on it. GitHub keeps it restorable for 30 days. A public version with
// more than 5,000 downloads cannot be deleted; GitHub's message is
// reported. tidekeeper never deletes whole packages.
func (a *Adapter) Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error) {
	if err := godigest.Digest(digest).Validate(); err != nil {
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, err)
	}
	id, ok, err := a.versionID(ctx, repo, digest)
	switch {
	case err != nil: // a missing package or owner is a configuration error, not a no-op
		return "", err
	case !ok:
		return providers.NoOp, nil // already gone
	}
	path, err := a.packagePath(ctx, repo)
	if err != nil {
		return "", err
	}
	u, err := a.endpoint(path+"/versions/"+strconv.FormatInt(id, 10), nil)
	if err != nil {
		return "", err
	}
	resp, err := a.call(ctx, http.MethodDelete, u)
	if errors.Is(err, errNotFound) {
		return providers.NoOp, nil
	}
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	a.forget(repo, digest)
	return providers.Deleted, nil
}

// Untag is not available on GHCR: no REST endpoint removes a single tag
// (docs/providers/ghcr.md §4).
func (a *Adapter) Untag(_ context.Context, repo, tag string) (providers.Outcome, error) {
	if !oci.ValidTag(tag) {
		return "", fmt.Errorf("untag %s:%s: invalid tag", repo, tag)
	}
	return "", fmt.Errorf("untag %s:%s: GHCR cannot remove a single tag: %w", repo, tag, providers.ErrUnsupported)
}

// versionID maps a digest to its version: from the last listing, or a
// fresh one when the digest is not there.
func (a *Adapter) versionID(ctx context.Context, repo string, digest core.Digest) (int64, bool, error) {
	a.mu.Lock()
	id, ok := a.versions[repo][digest]
	a.mu.Unlock()
	if ok {
		return id, true, nil
	}
	vs, err := a.listVersions(ctx, repo)
	if err != nil {
		return 0, false, err
	}
	for _, v := range vs {
		if core.Digest(v.Name) == digest {
			return v.ID, true, nil
		}
	}
	return 0, false, nil
}

func (a *Adapter) forget(repo string, digest core.Digest) {
	a.mu.Lock()
	delete(a.versions[repo], digest)
	a.mu.Unlock()
}

// Endpoint implements providers.Prober.
func (a *Adapter) Endpoint() providers.Endpoint { return a.reg.Endpoint() }

// Ping implements providers.Prober with GET /rate_limit, which needs only
// a valid token, does not count against the limit, and carries the token's
// scopes. It returns GitHub's Date.
func (a *Adapter) Ping(ctx context.Context) (time.Time, error) {
	resp, _, err := a.rateLimit(ctx)
	if err != nil {
		return time.Time{}, err
	}
	d, _ := http.ParseTime(resp.Get("Date"))
	return d, nil
}

func (a *Adapter) rateLimit(ctx context.Context) (http.Header, bool, error) {
	u, err := a.endpoint("/rate_limit", nil)
	if err != nil {
		return nil, false, err
	}
	resp, err := a.call(ctx, http.MethodGet, u)
	if err != nil {
		return nil, false, err
	}
	_ = resp.Body.Close()
	_, hasScopes := resp.Header["X-Oauth-Scopes"]
	return resp.Header, hasScopes, nil
}

// RepositoryExists implements providers.Prober (GET the package).
func (a *Adapter) RepositoryExists(ctx context.Context, repo string) (bool, error) {
	path, err := a.packagePath(ctx, repo)
	if errors.Is(err, providers.ErrRepositoryNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var pkg struct{}
	err = a.getJSON(ctx, path, nil, &pkg)
	if errors.Is(err, errNotFound) {
		return false, nil
	}
	return err == nil, err
}

// DeletePermission implements providers.Prober from the classic PAT's
// scopes (X-OAuth-Scopes). The package admin role that deletion also needs
// is not exposed by any API, so a token with the scopes is "unverifiable"
// rather than granted (docs/providers/ghcr.md §7).
func (a *Adapter) DeletePermission(ctx context.Context, _ string) (providers.Permission, string, error) {
	h, hasScopes, err := a.rateLimit(ctx)
	if err != nil {
		return "", "", err
	}
	if !hasScopes {
		return providers.PermissionUnverifiable, "token without X-OAuth-Scopes (GITHUB_TOKEN?): scopes and package role cannot be checked", nil
	}
	scopes := splitScopes(h.Get("X-Oauth-Scopes"))
	if !scopes["delete:packages"] {
		return providers.PermissionDenied, "token scopes lack delete:packages", nil
	}
	return providers.PermissionUnverifiable, "token has delete:packages; the package admin role cannot be checked through the API", nil
}

func splitScopes(h string) map[string]bool {
	out := map[string]bool{}
	for _, f := range strings.Split(h, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out[f] = true
		}
	}
	return out
}

// ResolveTag implements providers.TagResolver through ghcr.io.
func (a *Adapter) ResolveTag(ctx context.Context, repo, tag string) (core.Digest, error) {
	return a.reg.ResolveTag(ctx, repo, tag)
}

// ManifestExists implements providers.TagResolver through the Distribution API.
func (a *Adapter) ManifestExists(ctx context.Context, repo string, digest core.Digest) (bool, error) {
	return a.reg.ManifestExists(ctx, repo, digest)
}

// PushArtifact implements providers.ArtifactStore (needs write:packages).
func (a *Adapter) PushArtifact(ctx context.Context, repo, tag, mediaType string, data []byte) (core.Digest, error) {
	return a.reg.PushArtifact(ctx, repo, tag, mediaType, data)
}

// FetchArtifact implements providers.ArtifactStore.
func (a *Adapter) FetchArtifact(ctx context.Context, repo, tag, mediaType string, maxBytes int64) ([]byte, core.Digest, error) {
	return a.reg.FetchArtifact(ctx, repo, tag, mediaType, maxBytes)
}
