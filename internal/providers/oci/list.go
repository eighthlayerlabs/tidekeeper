package oci

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	godigest "github.com/opencontainers/go-digest"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/content"
	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry/remote"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/par"
)

const (
	// maxIndexDepth bounds nested indexes; deeper graphs fail the repository.
	maxIndexDepth = 4
	// maxConfigBytes bounds image config downloads; larger configs leave the
	// creation time unknown instead of failing.
	maxConfigBytes = 4 << 20
)

// ListRepositories reads /v2/_catalog. It is not part of the OCI spec;
// registries without it need discovery.repositories.
func (a *Adapter) ListRepositories(ctx context.Context) ([]string, error) {
	reg, err := a.registry()
	if err != nil {
		return nil, err
	}
	var names []string
	err = reg.Repositories(ctx, "", func(page []string) error {
		names = append(names, page...)
		return nil
	})
	if err != nil {
		return nil, classifyCatalog(err)
	}
	return names, nil
}

// ListManifests lists the tags of repo, resolves them to digests and walks
// the manifest graph (index children included), plus, with
// DiscoverReferrers, the referrers of what it found (ADR 0048). Other
// untagged manifests are invisible through the OCI API and are not returned.
func (a *Adapter) ListManifests(ctx context.Context, repo string) ([]core.Manifest, error) {
	return a.ListManifestsFrom(ctx, repo, nil)
}

// ListManifestsFrom is ListManifests plus extra roots: digests known from a
// provider's own API (e.g. GHCR's untagged package versions), walked like
// tags so their structure (index children, subject) is known. A root that
// no longer exists is skipped.
func (a *Adapter) ListManifestsFrom(ctx context.Context, repo string, roots []core.Digest) ([]core.Manifest, error) {
	r, err := a.repository(repo)
	if err != nil {
		return nil, err
	}
	tags, err := a.listTags(ctx, r)
	if err != nil {
		return nil, classify(err)
	}
	byTag, err := a.resolveTags(ctx, r, tags)
	if err != nil {
		return nil, classify(err)
	}
	g := &graph{byDigest: map[core.Digest]*parsed{}, tags: map[core.Digest][]string{}}
	var level []ocispec.Descriptor
	for _, t := range tags {
		desc, ok := byTag[t]
		if !ok {
			continue // tag removed while listing
		}
		d := core.Digest(desc.Digest.String())
		if len(g.tags[d]) == 0 {
			level = append(level, desc)
		}
		g.tags[d] = append(g.tags[d], t)
	}
	extra, err := a.resolveRoots(ctx, r, g, roots)
	if err != nil {
		return nil, classify(err)
	}
	level = append(level, extra...)
	if err := a.walk(ctx, r, g, level); err != nil {
		return nil, classify(err)
	}
	if a.referrers {
		a.discoverReferrers(ctx, r, g)
	}
	finishIndexes(g.byDigest)
	ms := assemble(g.byDigest, g.tags)
	providers.MarkSignatureTags(ms)
	return ms, nil
}

// listTags returns every tag except the referrers tag schema.
func (a *Adapter) listTags(ctx context.Context, r *remote.Repository) ([]string, error) {
	var tags []string
	err := r.Tags(ctx, "", func(page []string) error {
		for _, t := range page {
			if !isReferrersTag(t) {
				tags = append(tags, t)
			}
		}
		return nil
	})
	return tags, err
}

// resolveTags resolves every tag to its descriptor (HEAD). Tags deleted
// concurrently are omitted.
func (a *Adapter) resolveTags(ctx context.Context, r *remote.Repository, tags []string) (map[string]ocispec.Descriptor, error) {
	var mu sync.Mutex
	out := make(map[string]ocispec.Descriptor, len(tags))
	err := par.Each(ctx, len(tags), a.concurrency, func(ctx context.Context, i int) error {
		desc, err := r.Resolve(ctx, tags[i])
		if errors.Is(err, errdef.ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("resolve tag %s: %w", tags[i], err)
		}
		mu.Lock()
		out[tags[i]] = desc
		mu.Unlock()
		return nil
	})
	return out, err
}

// resolveRoots resolves the extra roots that no tag already reaches (HEAD
// by digest, for the media type and size).
func (a *Adapter) resolveRoots(ctx context.Context, r *remote.Repository, g *graph, roots []core.Digest) ([]ocispec.Descriptor, error) {
	var todo []core.Digest
	for _, d := range roots {
		// Never a tag: a provider's root that is not a digest fails the
		// listing rather than be resolved as a tag.
		if err := godigest.Digest(d).Validate(); err != nil {
			return nil, fmt.Errorf("root %q is not a digest: %w", d, err)
		}
		if _, tagged := g.tags[d]; !tagged && !slices.Contains(todo, d) {
			todo = append(todo, d)
		}
	}
	out := make([]*ocispec.Descriptor, len(todo))
	err := par.Each(ctx, len(todo), a.concurrency, func(ctx context.Context, i int) error {
		desc, err := r.Resolve(ctx, string(todo[i]))
		if errors.Is(err, errdef.ErrNotFound) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("resolve %s: %w", todo[i], err)
		}
		out[i] = &desc
		return nil
	})
	var descs []ocispec.Descriptor
	for _, d := range out {
		if d != nil {
			descs = append(descs, *d)
		}
	}
	return descs, err
}

// graph accumulates the manifests of one repository.
type graph struct {
	mu       sync.Mutex
	byDigest map[core.Digest]*parsed
	tags     map[core.Digest][]string
}

// walk fetches manifests level by level: tagged manifests first, then the
// children of the indexes found, up to maxIndexDepth.
func (a *Adapter) walk(ctx context.Context, r *remote.Repository, g *graph, level []ocispec.Descriptor) error {
	for depth := 0; len(level) > 0; depth++ {
		if depth > maxIndexDepth {
			return fmt.Errorf("index nesting deeper than %d levels", maxIndexDepth)
		}
		fetched := make([]*parsed, len(level))
		err := par.Each(ctx, len(level), a.concurrency, func(ctx context.Context, i int) error {
			p, err := a.fetchManifest(ctx, r, level[i], depth > 0)
			fetched[i] = p
			return err
		})
		if err != nil {
			return err
		}
		level = g.add(fetched)
	}
	return nil
}

// add records fetched manifests and returns the children not seen yet.
func (g *graph) add(fetched []*parsed) []ocispec.Descriptor {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, p := range fetched {
		if p != nil {
			g.byDigest[p.m.Digest] = p
		}
	}
	var next []ocispec.Descriptor
	queued := map[core.Digest]bool{}
	for _, p := range fetched {
		if p == nil {
			continue
		}
		for _, c := range p.children {
			d := core.Digest(c.Digest.String())
			if _, seen := g.byDigest[d]; !seen && !queued[d] {
				queued[d] = true
				next = append(next, c)
			}
		}
	}
	return next
}

// fetchManifest downloads and parses one manifest and, for images, its
// config. A child referenced by an index but missing from the registry is
// skipped (nil) rather than failing the repository.
func (a *Adapter) fetchManifest(ctx context.Context, r *remote.Repository, desc ocispec.Descriptor, child bool) (*parsed, error) {
	body, err := content.FetchAll(ctx, r.Manifests(), desc)
	if child && errors.Is(err, errdef.ErrNotFound) {
		a.log.Warn("index child not found", "registry.host", a.endpoint, "repository", r.Reference.Repository, "digest", desc.Digest.String())
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fetch manifest %s: %w", desc.Digest, err)
	}
	p, err := parseManifest(desc, body)
	if err != nil {
		return nil, err
	}
	p.m.Platform = descPlatform(desc)
	if p.config != nil {
		a.readConfig(ctx, r, &p)
	}
	return &p, nil
}

// readConfig fills date and platform from the image config. Failures only
// leave them unknown: the decision engine treats unknown dates conservatively.
func (a *Adapter) readConfig(ctx context.Context, r *remote.Repository, p *parsed) {
	if p.config.Size > maxConfigBytes {
		return
	}
	body, err := content.FetchAll(ctx, r.Blobs(), *p.config)
	if err == nil {
		err = applyConfig(&p.m, body)
	}
	if err != nil {
		a.log.Warn("image config unreadable; creation time unknown", "registry.host", a.endpoint,
			"repository", r.Reference.Repository, "digest", string(p.m.Digest), "error.message", err.Error())
	}
}
