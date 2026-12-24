package gar

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

const maxPages = 10000

// Wire types of the Artifact Registry REST API v1 (Repository, Version,
// Tag).
type (
	repository struct {
		DockerConfig struct {
			ImmutableTags bool `json:"immutableTags"`
		} `json:"dockerConfig"`
		CleanupPolicies     map[string]cleanupPolicy `json:"cleanupPolicies"`
		CleanupPolicyDryRun bool                     `json:"cleanupPolicyDryRun"`
	}
	cleanupPolicy struct {
		Action string `json:"action"` // DELETE or KEEP
	}
	version struct {
		Name       string    `json:"name"` // …/versions/sha256:…
		CreateTime time.Time `json:"createTime"`
		UpdateTime time.Time `json:"updateTime"`
		Metadata   struct {
			ImageSizeBytes flexInt `json:"imageSizeBytes"`
		} `json:"metadata"`
	}
	tag struct {
		Name    string `json:"name"`    // …/tags/TAG
		Version string `json:"version"` // …/versions/sha256:…
	}
)

// flexInt accepts a JSON number or a string (proto3 JSON encodes int64 as
// a string; the metadata struct is free-form).
type flexInt int64

func (f *flexInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	*f = flexInt(n)
	return err
}

// location identifies a tidekeeper repository in Artifact Registry.
type location struct {
	project, repository, pkg string
}

// parse maps "<project>/<repository>/<image>" (pkg.dev) or
// "<project>/<image>" (gcr.io, whose repository is the host).
func (a *Adapter) parse(repo string) (location, error) {
	parts := strings.Split(repo, "/")
	if a.gcr {
		if len(parts) < 2 {
			return location{}, fmt.Errorf("repository %q: gcr.io repositories are <project>/<image>", repo)
		}
		return location{project: parts[0], repository: a.host, pkg: strings.Join(parts[1:], "/")}, nil
	}
	if len(parts) < 3 {
		return location{}, fmt.Errorf("repository %q: Artifact Registry repositories are <project>/<repository>/<image>", repo)
	}
	return location{project: parts[0], repository: parts[1], pkg: strings.Join(parts[2:], "/")}, nil
}

func (a *Adapter) repoPath(l location) string {
	return "/projects/" + url.PathEscape(l.project) + "/locations/" + url.PathEscape(a.location) +
		"/repositories/" + url.PathEscape(l.repository)
}

// pkgPath escapes the "/" of nested image names as %2F (docs/providers/gar.md
// §2: "the slashes are escaped"; the exact form is unverified).
func (a *Adapter) pkgPath(l location) string {
	return a.repoPath(l) + "/packages/" + url.PathEscape(l.pkg)
}

func (a *Adapter) url(path string, q url.Values) (*url.URL, error) {
	u, err := url.Parse(a.apiBase + path)
	if err != nil {
		return nil, err
	}
	if q != nil {
		u.RawQuery = q.Encode()
	}
	return u, nil
}

// pages walks a listing with pageToken/nextPageToken.
func (a *Adapter) pages(ctx context.Context, path string, q url.Values, page func(json.RawMessage) error) error {
	if q == nil {
		q = url.Values{}
	}
	q.Set("pageSize", strconv.Itoa(a.pageSize))
	for n := 0; ; n++ {
		if n == maxPages {
			return fmt.Errorf("GET %s: more than %d pages", path, maxPages)
		}
		u, err := a.url(path, q)
		if err != nil {
			return err
		}
		var raw json.RawMessage
		if err := a.client.GetJSON(ctx, u, &raw); err != nil {
			return err
		}
		if err := page(raw); err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
		var next struct {
			NextPageToken string `json:"nextPageToken"`
		}
		if err := json.Unmarshal(raw, &next); err != nil || next.NextPageToken == "" {
			return err
		}
		q.Set("pageToken", next.NextPageToken)
	}
}

// ListRepositories fails: the projects are not known in advance, so
// discovery.repositories is required (validation enforces it).
func (a *Adapter) ListRepositories(context.Context) ([]string, error) {
	return nil, providers.ErrNoCatalog
}

func (a *Adapter) getRepository(ctx context.Context, l location) (repository, error) {
	u, err := a.url(a.repoPath(l), nil)
	if err != nil {
		return repository{}, err
	}
	var r repository
	err = a.client.GetJSON(ctx, u, &r)
	if errors.Is(err, rest.ErrNotFound) {
		return r, fmt.Errorf("%s: %w", l.repository, providers.ErrRepositoryNotFound)
	}
	return r, err
}

// ListManifests lists the image's versions and tags, and walks the graph
// from every version on the Docker endpoint for structure. Dates are
// Artifact Registry's createTime and updateTime; there is no pull date.
// With immutable tags enabled, every tagged manifest is immutable (only
// untagged ones may be deleted).
func (a *Adapter) ListManifests(ctx context.Context, repo string) ([]core.Manifest, error) {
	l, err := a.parse(repo)
	if err != nil {
		return nil, err
	}
	r, err := a.getRepository(ctx, l)
	if err != nil {
		return nil, err
	}
	a.warnCleanupPolicies(repo, r)
	versions, tags, err := a.listVersions(ctx, l)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", repo, err)
	}
	recs, roots, err := records(versions, tags)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", repo, err)
	}
	graph, err := a.reg.ListManifestsFrom(ctx, repo, roots)
	if err != nil {
		return nil, err
	}
	ms := oci.Merge(recs, graph)
	if r.DockerConfig.ImmutableTags {
		for i := range ms {
			ms[i].Immutable = len(ms[i].Tags) > 0
		}
	}
	providers.MarkSignatureTags(ms)
	return ms, nil
}

// records turns the Artifact Registry versions and their tags into merge
// records and walk roots.
func records(versions []version, tags map[core.Digest][]string) ([]oci.Record, []core.Digest, error) {
	recs := make([]oci.Record, 0, len(versions))
	roots := make([]core.Digest, 0, len(versions))
	for _, v := range versions {
		d := core.Digest(lastSegment(v.Name))
		// Fail closed: a version not named by its digest would be walked as a tag.
		if err := godigest.Digest(d).Validate(); err != nil {
			return nil, nil, fmt.Errorf("version %q is not named by a digest", v.Name)
		}
		rec := oci.Record{Digest: d, Created: known(v.CreateTime), Updated: known(v.UpdateTime), SizeBytes: int64(v.Metadata.ImageSizeBytes)}
		for _, t := range tags[d] {
			rec.Tags = append(rec.Tags, core.Tag{Name: t, Created: rec.Updated, Updated: rec.Updated})
		}
		recs, roots = append(recs, rec), append(roots, d)
	}
	return recs, roots, nil
}

// warnCleanupPolicies: native delete policies know nothing about
// Kubernetes usage and may delete what tidekeeper keeps.
func (a *Adapter) warnCleanupPolicies(repo string, r repository) {
	if r.CleanupPolicyDryRun {
		return
	}
	for id, p := range r.CleanupPolicies {
		if p.Action == "DELETE" {
			a.log.Warn("Artifact Registry cleanup policy deletes images regardless of Kubernetes usage; set cleanupPolicyDryRun or remove it",
				"repository", repo, "policy", id)
		}
	}
}

// listVersions returns the versions of the image and the tags of each
// version (the tags listing, not relatedTags, which stops at 100).
func (a *Adapter) listVersions(ctx context.Context, l location) ([]version, map[core.Digest][]string, error) {
	var versions []version
	err := a.pages(ctx, a.pkgPath(l)+"/versions", url.Values{"view": {"FULL"}}, func(raw json.RawMessage) error {
		var p struct {
			Versions []version `json:"versions"`
		}
		err := json.Unmarshal(raw, &p)
		versions = append(versions, p.Versions...)
		return err
	})
	if errors.Is(err, rest.ErrNotFound) {
		return nil, nil, providers.ErrRepositoryNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	tags := map[core.Digest][]string{}
	err = a.pages(ctx, a.pkgPath(l)+"/tags", nil, func(raw json.RawMessage) error {
		var p struct {
			Tags []tag `json:"tags"`
		}
		err := json.Unmarshal(raw, &p)
		for _, t := range p.Tags {
			d := core.Digest(lastSegment(t.Version))
			tags[d] = append(tags[d], lastSegment(t.Name))
		}
		return err
	})
	return versions, tags, err
}

// lastSegment returns the unescaped last path segment of a resource name.
func lastSegment(name string) string {
	s := name[strings.LastIndex(name, "/")+1:]
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

// known maps unset and migration-zeroed times to unknown. Stricter than
// providers.KnownTime: migrated gcr.io images can carry upload times on
// 1970-01-01 itself (docs/providers/gar.md §3).
func known(t time.Time) time.Time {
	if t.Before(time.Unix(86400, 0)) {
		return time.Time{}
	}
	return t.UTC()
}
