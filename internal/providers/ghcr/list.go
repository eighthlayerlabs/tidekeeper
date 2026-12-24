package ghcr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

// version is a package version (GitHub REST API, Packages).
type version struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"` // the manifest digest for container packages
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Metadata  struct {
		Container struct {
			Tags []string `json:"tags"`
		} `json:"container"`
	} `json:"metadata"`
}

// ListRepositories fails: GHCR has no catalog without knowing the owners, so
// discovery.repositories is required (validation enforces it).
func (a *Adapter) ListRepositories(context.Context) ([]string, error) {
	return nil, providers.ErrNoCatalog
}

// ownerPath returns "/orgs/<owner>" or "/users/<owner>", asking GitHub
// once per owner.
func (a *Adapter) ownerPath(ctx context.Context, owner string) (string, error) {
	a.mu.Lock()
	kind, ok := a.owners[owner]
	a.mu.Unlock()
	if !ok {
		var u struct {
			Type string `json:"type"`
		}
		err := a.getJSON(ctx, "/users/"+url.PathEscape(owner), nil, &u)
		if errors.Is(err, errNotFound) {
			return "", fmt.Errorf("owner %s: %w", owner, providers.ErrRepositoryNotFound)
		}
		if err != nil {
			return "", err
		}
		kind = "users"
		if u.Type == "Organization" {
			kind = "orgs"
		}
		a.mu.Lock()
		a.owners[owner] = kind
		a.mu.Unlock()
	}
	return "/" + kind + "/" + url.PathEscape(owner), nil
}

// packagePath is the REST path of a container package; "/" in the package
// name is encoded as %2F.
func (a *Adapter) packagePath(ctx context.Context, repo string) (string, error) {
	owner, pkg, err := splitRepository(repo)
	if err != nil {
		return "", err
	}
	base, err := a.ownerPath(ctx, owner)
	if err != nil {
		return "", err
	}
	return base + "/packages/container/" + url.PathEscape(pkg), nil
}

// listVersions returns the active versions of a package.
func (a *Adapter) listVersions(ctx context.Context, repo string) ([]version, error) {
	path, err := a.packagePath(ctx, repo)
	if err != nil {
		return nil, err
	}
	var out []version
	err = a.pages(ctx, path+"/versions", url.Values{"state": {"active"}}, func(raw json.RawMessage) error {
		var page []version
		if err := json.Unmarshal(raw, &page); err != nil {
			return err
		}
		out = append(out, page...)
		return nil
	})
	if errors.Is(err, errNotFound) {
		return nil, fmt.Errorf("%s: %w", repo, providers.ErrRepositoryNotFound)
	}
	if err != nil {
		return nil, err
	}
	for _, v := range out {
		// Fail closed if a version is not named by its digest: deletion
		// matches versions to manifests by digest.
		if err := godigest.Digest(v.Name).Validate(); err != nil {
			return nil, fmt.Errorf("%s: version %d is named %q, not a digest", repo, v.ID, v.Name)
		}
	}
	return out, nil
}

// ListManifests merges the package versions with the manifest graph read
// from ghcr.io. Every version is a root of the graph walk, so an untagged
// index's children are known and protected while it is kept; GHCR lists
// those children as separate untagged versions (docs/providers/ghcr.md §3).
func (a *Adapter) ListManifests(ctx context.Context, repo string) ([]core.Manifest, error) {
	vs, err := a.listVersions(ctx, repo)
	if err != nil {
		return nil, err
	}
	recs, err := records(vs)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", repo, err)
	}
	roots := make([]core.Digest, 0, len(recs))
	for _, r := range recs {
		roots = append(roots, r.Digest)
	}
	graph, err := a.reg.ListManifestsFrom(ctx, repo, roots)
	if err != nil {
		return nil, err
	}
	ms := oci.Merge(recs, graph)
	ids := make(map[core.Digest]int64, len(vs))
	for _, v := range vs {
		ids[core.Digest(v.Name)] = v.ID
	}
	a.mu.Lock()
	a.versions[repo] = ids
	a.mu.Unlock()
	providers.MarkSignatureTags(ms)
	return ms, nil
}

// records maps versions to oci.Merge records. Dates are GitHub's:
// created_at and updated_at (moving a tag onto a version updates it);
// tags carry the version's updated_at.
// A container version is named by its manifest digest; anything else fails
// the listing (it would be walked as a tag).
func records(vs []version) ([]oci.Record, error) {
	out := make([]oci.Record, 0, len(vs))
	for _, v := range vs {
		if err := godigest.Digest(v.Name).Validate(); err != nil {
			return nil, fmt.Errorf("version %d (%q) is not named by a digest", v.ID, v.Name)
		}
		r := oci.Record{Digest: core.Digest(v.Name), Created: providers.KnownTime(v.CreatedAt), Updated: providers.KnownTime(v.UpdatedAt)}
		for _, t := range v.Metadata.Container.Tags {
			r.Tags = append(r.Tags, core.Tag{Name: t, Created: r.Updated, Updated: r.Updated})
		}
		out = append(out, r)
	}
	return out, nil
}
