package oci

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	godigest "github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry/remote"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/par"
)

// maxReferrerDepth bounds referrers of referrers (a signature of an SBOM of
// an image is depth 2).
const maxReferrerDepth = 4

// discoverReferrers asks the referrers API (or, where the registry lacks
// it, the referrers tag schema) for the referrers of every manifest in the
// graph, walks the ones not listed yet and repeats for those (ADR 0048).
// Referrers without a tag are invisible otherwise. A failure only leaves
// referrers unlisted, which is safe (an unlisted manifest is never
// deleted): it is logged once and discovery stops for the repository.
func (a *Adapter) discoverReferrers(ctx context.Context, r *remote.Repository, g *graph) {
	asked := map[core.Digest]bool{}
	for depth := 0; depth <= maxReferrerDepth; depth++ {
		subjects := unasked(g, asked)
		if len(subjects) == 0 {
			return
		}
		found, err := a.referrersOf(ctx, r, subjects)
		if err != nil {
			a.warnDiscovery(r, err)
			return
		}
		level := make([]ocispec.Descriptor, 0, len(found))
		for _, d := range found {
			if _, listed := g.byDigest[core.Digest(d.Digest.String())]; !listed {
				level = append(level, d)
			}
		}
		if len(level) == 0 {
			return
		}
		if err := a.walk(ctx, r, g, level); err != nil {
			a.warnDiscovery(r, err)
			return
		}
	}
}

func (a *Adapter) warnDiscovery(r *remote.Repository, err error) {
	a.log.Warn("referrers discovery stopped; referrers without a tag are not listed",
		"registry.host", a.endpoint, "repository", r.Reference.Repository, "error.message", err.Error())
}

// unasked returns the digests of the graph not asked about yet, sorted.
func unasked(g *graph, asked map[core.Digest]bool) []core.Digest {
	var out []core.Digest
	for d := range g.byDigest {
		if !asked[d] {
			asked[d] = true
			out = append(out, d)
		}
	}
	slices.Sort(out)
	return out
}

// referrersOf returns the referrer descriptors of every subject, without
// duplicates.
func (a *Adapter) referrersOf(ctx context.Context, r *remote.Repository, subjects []core.Digest) ([]ocispec.Descriptor, error) {
	pages := make([][]ocispec.Descriptor, len(subjects))
	err := par.Each(ctx, len(subjects), a.concurrency, func(ctx context.Context, i int) error {
		desc := ocispec.Descriptor{Digest: godigest.Digest(subjects[i])}
		return r.Referrers(ctx, desc, "", func(page []ocispec.Descriptor) error {
			pages[i] = append(pages[i], page...)
			return nil
		})
	})
	if err != nil {
		return nil, classify(err)
	}
	var out []ocispec.Descriptor
	seen := map[godigest.Digest]bool{}
	for _, page := range pages {
		for _, d := range page {
			if !seen[d.Digest] {
				seen[d.Digest] = true
				out = append(out, d)
			}
		}
	}
	return out, nil
}

// ErrReferrersAPIUnsupported is returned by ReferrersByAPI when the
// registry has no referrers API.
var ErrReferrersAPIUnsupported = errors.New("the registry has no referrers API")

// ReferrersByAPI lists the referrers of subjects, and theirs, through the
// referrers API only, and builds them from the descriptors the API returns,
// without fetching them: for registries where a manifest GET counts as a
// pull (Docker Hub), it neither falls back to the referrers tag schema
// (a GET) nor downloads anything. Creation dates come from the
// org.opencontainers.image.created annotation when present; otherwise they
// are unknown, and minAge keeps those referrers.
func (a *Adapter) ReferrersByAPI(ctx context.Context, repo string, subjects []core.Digest) ([]core.Manifest, error) {
	r, err := a.repository(repo)
	if err != nil {
		return nil, err
	}
	if err := r.SetReferrersCapability(true); err != nil {
		return nil, err
	}
	w := &apiWalk{a: a, r: r, known: map[core.Digest]bool{}}
	for _, d := range subjects {
		w.known[d] = true
	}
	out, err := w.walk(ctx, slices.Clone(subjects))
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(x, y core.Manifest) int { return cmp.Compare(x.Digest, y.Digest) })
	return out, nil
}

// apiWalk collects referrers through the referrers API, level by level.
type apiWalk struct {
	a     *Adapter
	r     *remote.Repository
	mu    sync.Mutex
	known map[core.Digest]bool
	found []core.Manifest // this level's new referrers
}

// walk asks for the referrers of todo, then of those, level by level.
func (w *apiWalk) walk(ctx context.Context, todo []core.Digest) ([]core.Manifest, error) {
	if len(todo) > 0 {
		// One call first: a registry without the API gets one request,
		// not one per worker.
		if err := w.ask(ctx, todo[:1]); err != nil {
			return nil, err
		}
		todo = todo[1:]
	}
	var out []core.Manifest
	for depth := 0; ; depth++ {
		if err := w.ask(ctx, todo); err != nil {
			return nil, err
		}
		if len(w.found) == 0 {
			return out, nil
		}
		if depth >= maxReferrerDepth {
			return nil, fmt.Errorf("referrers nested deeper than %d levels", maxReferrerDepth)
		}
		todo = todo[:0]
		for _, m := range w.found {
			todo = append(todo, m.Digest)
		}
		slices.Sort(todo)
		out, w.found = append(out, w.found...), nil
	}
}

func (w *apiWalk) ask(ctx context.Context, subjects []core.Digest) error {
	err := par.Each(ctx, len(subjects), w.a.concurrency, func(ctx context.Context, i int) error {
		subject := subjects[i]
		return w.r.Referrers(ctx, ocispec.Descriptor{Digest: godigest.Digest(subject)}, "", func(page []ocispec.Descriptor) error {
			w.add(subject, page)
			return nil
		})
	})
	if errors.Is(err, errdef.ErrUnsupported) {
		return ErrReferrersAPIUnsupported
	}
	return classify(err)
}

func (w *apiWalk) add(subject core.Digest, page []ocispec.Descriptor) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, d := range page {
		if m, ok := referrerFrom(d, subject); ok && !w.known[m.Digest] {
			w.known[m.Digest] = true
			w.found = append(w.found, m)
		}
	}
}

// referrerFrom builds a manifest from a referrers API descriptor; ok is
// false for a malformed digest.
func referrerFrom(d ocispec.Descriptor, subject core.Digest) (core.Manifest, bool) {
	if d.Digest.Validate() != nil {
		return core.Manifest{}, false
	}
	created := buildTime(d.Annotations[annotationCreated])
	return core.Manifest{
		Digest: core.Digest(d.Digest.String()), MediaType: d.MediaType, ArtifactType: d.ArtifactType,
		Subject: subject, SizeBytes: d.Size, Created: created, Updated: created,
		Annotations: d.Annotations,
	}, true
}
