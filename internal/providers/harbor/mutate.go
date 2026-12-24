package harbor

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

// Delete removes an artifact by digest through the Harbor API, which also
// removes its tags, its signatures and the index children no other index
// references. Harbor refuses (412) an artifact holding an immutable tag or
// referenced by an index; the planner already skips immutable ones. An
// absent artifact is a no-op; an absent repository is an error. Space is reclaimed by Harbor's garbage collection.
func (a *Adapter) Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error) {
	project, name, err := splitRepository(repo)
	if err != nil {
		return "", err
	}
	// Never a tag: Harbor deletes the whole artifact for a tag reference.
	if err := godigest.Digest(digest).Validate(); err != nil {
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, err)
	}
	return a.remove(ctx, repo, repoPath(project, name, "artifacts", string(digest)), providers.Deleted)
}

// Untag removes one tag and keeps the artifact. Only the Harbor API can do
// it: Harbor rejects tag deletion through the Distribution API. With
// "garbage collection on untagged artifacts" enabled, Harbor deletes the
// untagged artifact at its next GC (docs/providers/harbor.md §6).
func (a *Adapter) Untag(ctx context.Context, repo, tagName string) (providers.Outcome, error) {
	project, name, err := splitRepository(repo)
	if err != nil {
		return "", err
	}
	if !oci.ValidTag(tagName) {
		return "", fmt.Errorf("untag %s:%s: invalid tag", repo, tagName)
	}
	return a.remove(ctx, repo, repoPath(project, name, "artifacts", tagName, "tags", tagName), providers.Untagged)
}

func (a *Adapter) remove(ctx context.Context, repo, path string, done providers.Outcome) (providers.Outcome, error) {
	resp, err := a.do(ctx, http.MethodDelete, path, nil)
	if errors.Is(err, errNotFound) {
		return providers.AbsentOrMissingRepository(ctx, a, repo)
	}
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	return done, nil
}
