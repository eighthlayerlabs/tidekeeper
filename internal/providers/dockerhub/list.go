package dockerhub

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/par"
)

const maxPages = 10000

// Wire types of the Hub API (docs/providers/dockerhub.md §3).
type (
	repository struct {
		Permissions struct {
			Read  bool `json:"read"`
			Write bool `json:"write"`
			Admin bool `json:"admin"`
		} `json:"permissions"`
		ImmutableTags *struct {
			Enabled bool     `json:"enabled"`
			Rules   []string `json:"rules"`
		} `json:"immutable_tags_settings"`
	}
	tagsPage struct {
		Next    string `json:"next"`
		Results []tag  `json:"results"`
	}
	tag struct {
		Name          string    `json:"name"`
		FullSize      int64     `json:"full_size"`
		LastUpdated   time.Time `json:"last_updated"`
		TagLastPulled time.Time `json:"tag_last_pulled"`
		TagLastPushed time.Time `json:"tag_last_pushed"`
		Images        []image   `json:"images"`
	}
	image struct {
		Architecture string    `json:"architecture"`
		Variant      string    `json:"variant"`
		OS           string    `json:"os"`
		Digest       string    `json:"digest"`
		Size         int64     `json:"size"`
		LastPulled   time.Time `json:"last_pulled"`
		LastPushed   time.Time `json:"last_pushed"`
	}
)

// ListRepositories fails: the namespaces to list are not known in
// advance, so discovery.repositories is required (validation enforces it).
func (a *Adapter) ListRepositories(context.Context) ([]string, error) {
	return nil, providers.ErrNoCatalog
}

func (a *Adapter) getRepository(ctx context.Context, repo string) (repository, error) {
	u, err := a.repoURL(repo, "")
	if err != nil {
		return repository{}, err
	}
	var r repository
	err = a.client.GetJSON(ctx, u, &r)
	if errors.Is(err, rest.ErrNotFound) {
		return r, fmt.Errorf("%s: %w", repo, providers.ErrRepositoryNotFound)
	}
	return r, err
}

// ListManifests lists the tags (Hub API), resolves each with HEAD and
// builds the manifests: an index's children are its tags' per-platform
// images. Referrers (signatures, SBOMs) come from the referrers API, built
// from its descriptors without a manifest GET, which Hub counts as a pull
// (ADR 0048). Other untagged manifests are not listed by any documented
// API, so they are invisible, as with the generic OCI adapter.
func (a *Adapter) ListManifests(ctx context.Context, repo string) ([]core.Manifest, error) {
	r, err := a.getRepository(ctx, repo)
	if err != nil {
		return nil, err
	}
	immutable, err := immutableMatcher(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", repo, err)
	}
	tags, err := a.listTags(ctx, repo)
	if err != nil {
		return nil, err
	}
	descs, err := a.resolve(ctx, repo, tags)
	if err != nil {
		return nil, err
	}
	ms := build(tags, descs, immutable)
	ms = append(ms, a.referrers(ctx, repo, ms)...)
	providers.MarkSignatureTags(ms)
	return ms, nil
}

// referrers lists the referrers of ms through the referrers API. Any
// failure only leaves them unlisted (never deleted): it is logged, and an
// API Hub does not have is not asked for again.
func (a *Adapter) referrers(ctx context.Context, repo string, ms []core.Manifest) []core.Manifest {
	if a.noReferrersAPI.Load() || len(ms) == 0 {
		return nil
	}
	subjects := make([]core.Digest, len(ms))
	for i, m := range ms {
		subjects[i] = m.Digest
	}
	refs, err := a.reg.ReferrersByAPI(ctx, repo, subjects)
	switch {
	case errors.Is(err, oci.ErrReferrersAPIUnsupported):
		a.noReferrersAPI.Store(true)
		a.log.Warn("Docker Hub has no referrers API: signatures and SBOMs without a tag are not listed", "repository", repo)
		return nil
	case err != nil:
		a.log.Warn("referrers not listed", "repository", repo, "error.message", err.Error())
		return nil
	}
	return refs
}

// immutableMatcher compiles the repository's immutability rules (RE2).
// Whether Hub anchors them is unverified, so any match protects.
func immutableMatcher(r repository) (func(string) bool, error) {
	if r.ImmutableTags == nil || !r.ImmutableTags.Enabled {
		return func(string) bool { return false }, nil
	}
	var res []*regexp.Regexp
	for _, rule := range r.ImmutableTags.Rules {
		re, err := regexp.Compile(rule)
		if err != nil {
			return nil, fmt.Errorf("immutable tag rule %q: %w", rule, err)
		}
		res = append(res, re)
	}
	return func(t string) bool {
		return slices.ContainsFunc(res, func(re *regexp.Regexp) bool { return re.MatchString(t) })
	}, nil
}

func (a *Adapter) listTags(ctx context.Context, repo string) ([]tag, error) {
	u, err := a.repoURL(repo, "/tags")
	if err != nil {
		return nil, err
	}
	u.RawQuery = url.Values{"page_size": {strconv.Itoa(a.pageSize)}}.Encode()
	var out []tag
	for n := 0; u != nil; n++ {
		if n == maxPages {
			return nil, fmt.Errorf("%s: more than %d tag pages", repo, maxPages)
		}
		var page tagsPage
		if err := a.client.GetJSON(ctx, u, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Results...)
		if u, err = a.nextPage(u, page.Next); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// nextPage follows Hub's absolute "next" URL on the same origin only.
func (a *Adapter) nextPage(cur *url.URL, next string) (*url.URL, error) {
	if next == "" {
		return nil, nil
	}
	u, err := cur.Parse(next)
	if err != nil {
		return nil, err
	}
	if u.Scheme != cur.Scheme || u.Host != cur.Host {
		return nil, fmt.Errorf("pagination points to another origin (%s://%s)", u.Scheme, u.Host)
	}
	return u, nil
}

// resolve HEADs every tag (no pull is counted).
func (a *Adapter) resolve(ctx context.Context, repo string, tags []tag) (map[string]ocispec.Descriptor, error) {
	var mu sync.Mutex
	out := make(map[string]ocispec.Descriptor, len(tags))
	err := par.Each(ctx, len(tags), a.concurrency, func(ctx context.Context, i int) error {
		desc, ok, err := a.reg.Head(ctx, repo, tags[i].Name)
		if err != nil || !ok {
			return err // a tag removed meanwhile is skipped
		}
		mu.Lock()
		out[tags[i].Name] = desc
		mu.Unlock()
		return nil
	})
	return out, err
}

func isIndex(mt string) bool {
	return mt == ocispec.MediaTypeImageIndex || mt == "application/vnd.docker.distribution.manifest.list.v2+json"
}

// build assembles manifests. Dates are Hub's: a manifest's created and
// updated are the earliest and latest push recorded for it, its last pull
// the latest pull of its tags or images.
func build(tags []tag, descs map[string]ocispec.Descriptor, immutable func(string) bool) []core.Manifest {
	byDigest := map[core.Digest]*core.Manifest{}
	get := func(d string) *core.Manifest {
		m := byDigest[core.Digest(d)]
		if m == nil {
			m = &core.Manifest{Digest: core.Digest(d)}
			byDigest[core.Digest(d)] = m
		}
		return m
	}
	for _, t := range tags {
		desc, ok := descs[t.Name]
		if !ok {
			continue
		}
		m := get(desc.Digest.String())
		m.MediaType = desc.MediaType
		pushed := providers.KnownTime(t.TagLastPushed)
		m.Tags = append(m.Tags, core.Tag{Name: t.Name, Created: pushed, Updated: pushed})
		m.Immutable = m.Immutable || immutable(t.Name)
		stamp(m, pushed, providers.KnownTime(t.TagLastPulled))
		if isIndex(desc.MediaType) {
			addChildren(m, t.Images, get)
		} else {
			addImage(m, t)
		}
	}
	out := make([]core.Manifest, 0, len(byDigest))
	for _, m := range byDigest {
		slices.SortFunc(m.Tags, func(x, y core.Tag) int { return strings.Compare(x.Name, y.Name) })
		out = append(out, *m)
	}
	slices.SortFunc(out, func(x, y core.Manifest) int { return strings.Compare(string(x.Digest), string(y.Digest)) })
	return out
}

// addImage takes platform, size and dates from the tag's image entry.
func addImage(m *core.Manifest, t tag) {
	for _, im := range t.Images {
		if core.Digest(im.Digest) == m.Digest {
			m.Platform, m.SizeBytes = platform(im), im.Size
			stamp(m, providers.KnownTime(im.LastPushed), providers.KnownTime(im.LastPulled))
		}
	}
	if m.SizeBytes == 0 {
		m.SizeBytes = t.FullSize
	}
}

func addChildren(m *core.Manifest, images []image, get func(string) *core.Manifest) {
	m.SizeIsBound = true
	for _, im := range images {
		d := core.Digest(im.Digest)
		if im.Digest == "" || slices.Contains(m.Children, d) {
			continue
		}
		m.Children = append(m.Children, d)
		m.SizeBytes += im.Size
		c := get(im.Digest)
		c.Platform, c.SizeBytes = platform(im), im.Size
		stamp(c, providers.KnownTime(im.LastPushed), providers.KnownTime(im.LastPulled))
	}
}

// stamp widens a manifest's push window and raises its last pull.
func stamp(m *core.Manifest, pushed, pulled time.Time) {
	if !pushed.IsZero() {
		if m.Created.IsZero() || pushed.Before(m.Created) {
			m.Created = pushed
		}
		if pushed.After(m.Updated) {
			m.Updated = pushed
		}
	}
	if !pulled.IsZero() && (m.LastPulled == nil || pulled.After(*m.LastPulled)) {
		m.LastPulled = &pulled
	}
}

func platform(im image) string {
	if im.OS == "" || im.Architecture == "" {
		return ""
	}
	p := im.OS + "/" + im.Architecture
	if im.Variant != "" {
		p += "/" + im.Variant
	}
	return p
}
