package harbor

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// Endpoint implements providers.Prober.
func (a *Adapter) Endpoint() providers.Endpoint { return a.reg.Endpoint() }

// Ping implements providers.Prober through the Distribution API, which
// checks the credentials and returns the server's Date.
func (a *Adapter) Ping(ctx context.Context) (time.Time, error) { return a.reg.Ping(ctx) }

// RepositoryExists implements providers.Prober.
func (a *Adapter) RepositoryExists(ctx context.Context, repo string) (bool, error) {
	_, err := a.repository(ctx, repo)
	if errors.Is(err, errNotFound) {
		return false, nil
	}
	return err == nil, err
}

// repository finds repo through the project's repository listing filtered
// by exact name, which needs only repository:list (reading the repository
// itself needs repository:read, which a minimal robot account lacks: seen
// against Harbor v2.16.0).
func (a *Adapter) repository(ctx context.Context, repo string) (repository, error) {
	project, _, err := splitRepository(repo)
	if err != nil {
		return repository{}, err
	}
	var found []repository
	q := url.Values{"q": {"name=" + repo}, "page_size": {"2"}}
	if err := a.getJSON(ctx, "/projects/"+url.PathEscape(project)+"/repositories", q, &found); err != nil {
		return repository{}, err
	}
	for _, r := range found {
		if r.Name == repo {
			return r, nil
		}
	}
	return repository{}, fmt.Errorf("repository %s: %w", repo, errNotFound)
}

// DeletePermission implements providers.Prober with Harbor's own
// permission listing for the repository's project (read-only, needs only
// authentication): delete needs artifact:delete, untag tag:delete.
func (a *Adapter) DeletePermission(ctx context.Context, repo string) (providers.Permission, string, error) {
	r, err := a.repository(ctx, repo)
	if err != nil {
		return "", "", err
	}
	q := url.Values{"scope": {"/project/" + strconv.FormatInt(r.ProjectID, 10)}, "relative": {"true"}}
	var perms []struct{ Resource, Action string }
	if err := a.getJSON(ctx, "/users/current/permissions", q, &perms); err != nil {
		return "", "", err
	}
	has := func(resource string) bool {
		for _, p := range perms {
			if p.Resource == resource && p.Action == "delete" {
				return true
			}
		}
		return false
	}
	switch {
	case has("artifact") && has("tag"):
		return providers.PermissionGranted, "Harbor permissions: artifact:delete and tag:delete", nil
	case has("artifact"):
		return providers.PermissionGranted, "Harbor permissions: artifact:delete (no tag:delete: untag will fail)", nil
	}
	return providers.PermissionDenied, fmt.Sprintf("Harbor permissions of project %d lack artifact:delete", r.ProjectID), nil
}

// ResolveTag implements providers.TagResolver through the Distribution API.
func (a *Adapter) ResolveTag(ctx context.Context, repo, tag string) (core.Digest, error) {
	return a.reg.ResolveTag(ctx, repo, tag)
}

// ManifestExists implements providers.TagResolver through the Distribution API.
func (a *Adapter) ManifestExists(ctx context.Context, repo string, digest core.Digest) (bool, error) {
	return a.reg.ManifestExists(ctx, repo, digest)
}

// PushArtifact implements providers.ArtifactStore through the Distribution API.
func (a *Adapter) PushArtifact(ctx context.Context, repo, tag, mediaType string, data []byte) (core.Digest, error) {
	return a.reg.PushArtifact(ctx, repo, tag, mediaType, data)
}

// FetchArtifact implements providers.ArtifactStore through the Distribution API.
func (a *Adapter) FetchArtifact(ctx context.Context, repo, tag, mediaType string, maxBytes int64) ([]byte, core.Digest, error) {
	return a.reg.FetchArtifact(ctx, repo, tag, mediaType, maxBytes)
}
