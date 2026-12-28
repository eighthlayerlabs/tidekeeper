package acr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

const (
	// rest.MaxPages bounds every paginated listing (fail instead of looping).
	// maxPageBytes bounds one page of /acr/v1 JSON.
	maxPageBytes = 32 << 20
)

// Wire types of the ACR data-plane API (OpenAPI 2021-07-01: Repositories,
// AcrManifests/ManifestAttributesBase, TagList/TagAttributesBase).
type (
	catalogPage struct {
		Repositories []string `json:"repositories"`
	}
	manifestsPage struct {
		Manifests []manifestAttrs `json:"manifests"`
	}
	manifestAttrs struct {
		Digest          string        `json:"digest"`
		ImageSize       int64         `json:"imageSize"`
		CreatedTime     time.Time     `json:"createdTime"`
		LastUpdateTime  time.Time     `json:"lastUpdateTime"`
		Architecture    string        `json:"architecture"`
		OS              string        `json:"os"`
		References      []platformRef `json:"references"`
		ConfigMediaType string        `json:"configMediaType"`
		Tags            []string      `json:"tags"`
		Changeable      changeable    `json:"changeableAttributes"`
	}
	platformRef struct {
		Digest string `json:"digest"`
	}
	tagsPage struct {
		Tags []tagAttrs `json:"tags"`
	}
	tagAttrs struct {
		Name           string     `json:"name"`
		Digest         string     `json:"digest"`
		CreatedTime    time.Time  `json:"createdTime"`
		LastUpdateTime time.Time  `json:"lastUpdateTime"`
		Changeable     changeable `json:"changeableAttributes"`
	}
	// changeable are the lock attributes; absent means enabled.
	changeable struct {
		DeleteEnabled *bool `json:"deleteEnabled"`
		WriteEnabled  *bool `json:"writeEnabled"`
	}
)

// locked reports a delete or write lock (docs/providers/acr.md §4: both block deletion).
func (c changeable) locked() bool {
	return (c.DeleteEnabled != nil && !*c.DeleteEnabled) || (c.WriteEnabled != nil && !*c.WriteEnabled)
}

// ListRepositories reads GET /acr/v1/_catalog. Scope-map tokens and
// identities without the catalog lister role cannot list it.
func (a *Adapter) ListRepositories(ctx context.Context) ([]string, error) {
	var names []string
	err := a.pages(ctx, "/acr/v1/_catalog", func(body []byte) error {
		var p catalogPage
		if err := json.Unmarshal(body, &p); err != nil {
			return err
		}
		names = append(names, p.Repositories...)
		return nil
	})
	if errors.Is(err, providers.ErrDenied) || errors.Is(err, providers.ErrRepositoryNotFound) {
		return nil, fmt.Errorf("%w (%w)", providers.ErrNoCatalog, err)
	}
	return names, err
}

// ListManifests lists every manifest of repo (tagged or not, index children
// included) with per-tag dates and lock attributes.
func (a *Adapter) ListManifests(ctx context.Context, repo string) ([]core.Manifest, error) {
	attrs, err := a.manifestAttrs(ctx, repo)
	if err != nil {
		return nil, err
	}
	tags, err := a.tagAttrs(ctx, repo)
	if err != nil {
		return nil, err
	}
	ms := buildManifests(attrs, tags)
	if err := providers.CheckDigests(ms); err != nil {
		return nil, fmt.Errorf("%s: %w", repo, err)
	}
	providers.MarkSignatureTags(ms)
	return ms, nil
}

func (a *Adapter) manifestAttrs(ctx context.Context, repo string) ([]manifestAttrs, error) {
	var out []manifestAttrs
	err := a.pages(ctx, "/acr/v1/"+repo+"/_manifests", func(body []byte) error {
		var p manifestsPage
		if err := json.Unmarshal(body, &p); err != nil {
			return err
		}
		out = append(out, p.Manifests...)
		return nil
	})
	return out, err
}

func (a *Adapter) tagAttrs(ctx context.Context, repo string) ([]tagAttrs, error) {
	var out []tagAttrs
	err := a.pages(ctx, "/acr/v1/"+repo+"/_tags", func(body []byte) error {
		var p tagsPage
		if err := json.Unmarshal(body, &p); err != nil {
			return err
		}
		out = append(out, p.Tags...)
		return nil
	})
	return out, err
}

// pages GETs path and follows rel="next" Links on the same origin.
func (a *Adapter) pages(ctx context.Context, path string, page func([]byte) error) error {
	u, err := url.Parse(a.reg.BaseURL() + path)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("n", strconv.Itoa(a.pageSize))
	q.Set("api-version", apiVersion)
	u.RawQuery = q.Encode()
	for i := 0; u != nil; i++ {
		if i >= rest.MaxPages {
			return fmt.Errorf("GET %s: more than %d pages", path, rest.MaxPages)
		}
		body, link, err := a.get(ctx, u)
		if err != nil {
			return err
		}
		if err := page(body); err != nil {
			return fmt.Errorf("GET %s: decode: %w", path, err)
		}
		if u, err = providers.NextPage(u, link); err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
	}
	return nil
}

// get performs one authenticated GET and returns the body and Link header.
func (a *Adapter) get(ctx context.Context, u *url.URL) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := a.reg.Do(req)
	if err != nil { // includes token endpoint rejections
		return nil, "", fmt.Errorf("GET %s: %w", u.Path, oci.Classify(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("GET %s: %w", u.Path, oci.Classify(oci.ErrorResponse(resp)))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("GET %s: %w", u.Path, err)
	}
	if len(body) > maxPageBytes {
		return nil, "", fmt.Errorf("GET %s: page larger than %d bytes", u.Path, maxPageBytes)
	}
	return body, resp.Header.Get("Link"), nil
}

// buildManifests merges manifest and tag attributes. A locked tag locks its
// manifest: whether ACR refuses to delete a manifest whose tag is locked is
// unverified, so tidekeeper assumes it must not (fail-closed).
func buildManifests(attrs []manifestAttrs, tags []tagAttrs) []core.Manifest {
	byDigest := map[string][]tagAttrs{}
	for _, t := range tags {
		byDigest[t.Digest] = append(byDigest[t.Digest], t)
	}
	sizes := map[string]int64{}
	for _, m := range attrs {
		sizes[m.Digest] = m.ImageSize
	}
	out := make([]core.Manifest, 0, len(attrs))
	for _, a := range attrs {
		out = append(out, toManifest(a, byDigest[a.Digest], sizes))
	}
	slices.SortFunc(out, func(x, y core.Manifest) int { return strings.Compare(string(x.Digest), string(y.Digest)) })
	return out
}

func toManifest(a manifestAttrs, tags []tagAttrs, sizes map[string]int64) core.Manifest {
	m := core.Manifest{
		Digest: core.Digest(a.Digest), Created: providers.KnownTime(a.CreatedTime), Updated: providers.KnownTime(a.LastUpdateTime),
		SizeBytes: a.ImageSize, Immutable: a.Changeable.locked(),
	}
	if a.OS != "" && a.Architecture != "" {
		m.Platform = a.OS + "/" + a.Architecture
	}
	if a.ConfigMediaType != "" && !isImageConfig(a.ConfigMediaType) {
		m.ArtifactType = a.ConfigMediaType
	}
	if len(a.References) > 0 {
		indexParts(&m, a.References, sizes)
	}
	m.Tags, m.Immutable = mergeTags(a, tags, m.Immutable)
	return m
}

// indexParts records the children of a manifest list / index; its size is
// the sum of its children's (an upper bound, ADR 0018), since the meaning
// of imageSize for indexes is unverified.
func indexParts(m *core.Manifest, refs []platformRef, sizes map[string]int64) {
	m.SizeBytes, m.SizeIsBound = 0, true
	for _, r := range refs {
		m.Children = append(m.Children, core.Digest(r.Digest))
		m.SizeBytes += sizes[r.Digest]
	}
}

// mergeTags prefers per-tag attributes; tag names only present in the
// manifest listing (concurrent change) get the manifest's dates.
func mergeTags(a manifestAttrs, tags []tagAttrs, locked bool) ([]core.Tag, bool) {
	seen := map[string]bool{}
	var out []core.Tag
	for _, t := range tags {
		out = append(out, core.Tag{Name: t.Name, Created: providers.KnownTime(t.CreatedTime), Updated: providers.KnownTime(t.LastUpdateTime)})
		seen[t.Name] = true
		locked = locked || t.Changeable.locked()
	}
	for _, n := range a.Tags {
		if !seen[n] {
			out = append(out, core.Tag{Name: n, Created: providers.KnownTime(a.CreatedTime), Updated: providers.KnownTime(a.LastUpdateTime)})
		}
	}
	slices.SortFunc(out, func(x, y core.Tag) int { return strings.Compare(x.Name, y.Name) })
	return out, locked
}

func isImageConfig(mt string) bool {
	return mt == "application/vnd.oci.image.config.v1+json" || mt == "application/vnd.docker.container.image.v1+json"
}
