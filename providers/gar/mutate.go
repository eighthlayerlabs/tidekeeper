package gar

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

// maxOperationWait bounds the wait for a delete operation.
const maxOperationWait = 5 * time.Minute

// operation is a long-running operation.
type operation struct {
	Name  string `json:"name"`
	Done  bool   `json:"done"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Delete deletes the version (DELETE …/versions/{digest}?force=true, which
// also deletes its tags) and waits for the operation. Space is reclaimed
// by Artifact Registry daily. An absent version is a no-op; an absent
// repository or package is an error.
func (a *Adapter) Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error) {
	if err := godigest.Digest(digest).Validate(); err != nil {
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, err)
	}
	l, err := a.parse(repo)
	if err != nil {
		return "", err
	}
	u, err := a.url(a.pkgPath(l)+"/versions/"+url.PathEscape(string(digest)), url.Values{"force": {"true"}})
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
	var op operation
	if err := rest.Decode(resp, &op); err != nil {
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, err)
	}
	if err := a.wait(ctx, op); err != nil {
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, err)
	}
	return providers.Deleted, nil
}

// wait polls the operation until done.
func (a *Adapter) wait(ctx context.Context, op operation) error {
	deadline := time.Now().Add(maxOperationWait)
	for !op.Done {
		if op.Name == "" {
			return errors.New("operation without a name")
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("operation %s not done after %s", op.Name, maxOperationWait)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-a.sleep(a.poll):
		}
		u, err := a.url("/"+op.Name, nil)
		if err != nil {
			return err
		}
		if err := a.client.GetJSON(ctx, u, &op); err != nil {
			return err
		}
	}
	if op.Error != nil {
		return fmt.Errorf("operation %s failed: %d %s", op.Name, op.Error.Code, op.Error.Message)
	}
	return nil
}

// Untag removes one tag and keeps the version (DELETE …/tags/{tag}).
// Immutable tags refuse it.
func (a *Adapter) Untag(ctx context.Context, repo, tag string) (providers.Outcome, error) {
	if !oci.ValidTag(tag) {
		return "", fmt.Errorf("untag %s:%s: invalid tag", repo, tag)
	}
	l, err := a.parse(repo)
	if err != nil {
		return "", err
	}
	u, err := a.url(a.pkgPath(l)+"/tags/"+url.PathEscape(tag), nil)
	if err != nil {
		return "", err
	}
	resp, err := a.client.Do(ctx, http.MethodDelete, u, nil)
	if errors.Is(err, rest.ErrNotFound) {
		return providers.NoOp, nil
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	return providers.Untagged, nil
}

// Endpoint implements providers.Prober.
func (a *Adapter) Endpoint() providers.Endpoint { return a.reg.Endpoint() }

// Ping implements providers.Prober on the Docker endpoint, which checks
// the token and returns the server's Date.
func (a *Adapter) Ping(ctx context.Context) (time.Time, error) { return a.reg.Ping(ctx) }

// RepositoryExists implements providers.Prober (GET the package).
func (a *Adapter) RepositoryExists(ctx context.Context, repo string) (bool, error) {
	l, err := a.parse(repo)
	if err != nil {
		return false, err
	}
	u, err := a.url(a.pkgPath(l), nil)
	if err != nil {
		return false, err
	}
	var pkg struct{}
	err = a.client.GetJSON(ctx, u, &pkg)
	if errors.Is(err, rest.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// DeletePermission implements providers.Prober with testIamPermissions on
// the Artifact Registry repository: read-only and exact for allow
// policies (docs/providers/gar.md §7).
func (a *Adapter) DeletePermission(ctx context.Context, repo string) (providers.Permission, string, error) {
	l, err := a.parse(repo)
	if err != nil {
		return "", "", err
	}
	u, err := a.url(a.repoPath(l)+":testIamPermissions", nil)
	if err != nil {
		return "", "", err
	}
	want := []string{"artifactregistry.versions.delete", "artifactregistry.tags.delete"}
	resp, err := a.client.Do(ctx, http.MethodPost, u, map[string][]string{"permissions": want})
	if err != nil {
		return "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Permissions []string `json:"permissions"`
	}
	if err := rest.Decode(resp, &out); err != nil {
		return "", "", err
	}
	has := map[string]bool{}
	for _, p := range out.Permissions {
		has[p] = true
	}
	switch {
	case has[want[0]] && has[want[1]]:
		return providers.PermissionGranted, "testIamPermissions: versions.delete and tags.delete", nil
	case has[want[0]]:
		return providers.PermissionGranted, "testIamPermissions: versions.delete (no tags.delete: untag will fail)", nil
	}
	return providers.PermissionDenied, "testIamPermissions: artifactregistry.versions.delete missing", nil
}

// ResolveTag implements providers.TagResolver.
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

// FetchArtifact implements providers.ArtifactStore.
func (a *Adapter) FetchArtifact(ctx context.Context, repo, tag, mediaType string, maxBytes int64) ([]byte, core.Digest, error) {
	return a.reg.FetchArtifact(ctx, repo, tag, mediaType, maxBytes)
}
