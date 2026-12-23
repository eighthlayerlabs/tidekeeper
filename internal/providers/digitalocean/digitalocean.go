// Package digitalocean is the DigitalOcean Container Registry adapter
// (tidekeeper-do). Manifests (untagged ones included), tags, dates,
// deletion and untag use the DigitalOcean API (/v2/registries); the
// manifest graph, tag resolution and usage snapshots use the Distribution
// API on registry.digitalocean.com through the oci adapter. Only the
// documented delete-digest and delete-tag endpoints are ever called with
// DELETE: the same token scope could delete whole repositories. Standard
// library only. Facts and sources: docs/providers/digitalocean.md;
// decisions: ADR 0043.
package digitalocean

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

const maxPages = 10000

// Options configure an Adapter directly (tests); Factory builds them from
// the configuration.
type Options struct {
	Endpoint  string // registry.digitalocean.com
	PlainHTTP bool   // tests only
	APIBase   string // default https://api.digitalocean.com
	Token     string // personal access token (registry:read, registry:delete)
	Transport http.RoundTripper
	UserAgent string
	Logger    *slog.Logger
	PageSize  int // default 100 (maximum 200)
	Sleep     func(time.Duration) <-chan time.Time
}

// Adapter implements providers.Provider for DOCR.
type Adapter struct {
	reg      *oci.Adapter
	client   *rest.Client
	apiBase  string
	pageSize int
}

var (
	_ providers.Provider      = (*Adapter)(nil)
	_ providers.Prober        = (*Adapter)(nil)
	_ providers.TagResolver   = (*Adapter)(nil)
	_ providers.ArtifactStore = (*Adapter)(nil)
)

// New builds an adapter. The registry login uses the API token as user
// and password, as DigitalOcean documents for docker login.
func New(o Options) (*Adapter, error) {
	reg, err := oci.New(oci.Options{
		Endpoint: o.Endpoint, PlainHTTP: o.PlainHTTP, Transport: o.Transport,
		Credential: orasauth.Credential{Username: o.Token, Password: o.Token},
		UserAgent:  o.UserAgent, Logger: o.Logger,
	})
	if err != nil {
		return nil, err
	}
	a := &Adapter{reg: reg, apiBase: strings.TrimSuffix(o.APIBase, "/"), pageSize: o.PageSize}
	if a.apiBase == "" {
		a.apiBase = "https://api.digitalocean.com"
	}
	if a.pageSize <= 0 || a.pageSize > 200 {
		a.pageSize = 100
	}
	a.client = &rest.Client{
		HTTP: rest.NewHTTPClient(o.Transport),
		Authorize: func(_ context.Context, r *http.Request) error {
			r.Header.Set("Authorization", "Bearer "+o.Token)
			return nil
		},
		Header: http.Header{"Accept": {"application/json"}}, UserAgent: o.UserAgent, Logger: o.Logger,
		Message: rest.MessageField("message"), Sleep: o.Sleep,
	}
	return a, nil
}

// Factory builds the adapter for a configured registry (providers.Factory).
// static-token is a personal access token; docker-config is the file
// `doctl registry docker-config` writes, whose password is an API token.
func Factory(r *config.Registry, env providers.Env) (providers.Provider, error) {
	var tok string
	var err error
	if r.AuthRef.AuthType == "docker-config" {
		var cred orasauth.Credential
		if cred, _, err = oci.Credential(r.AuthRef, r.Endpoint, env.Secrets); err == nil {
			tok = cred.Password
		}
	} else {
		tok, err = env.Secrets.Role(r.AuthRef, "token")
	}
	if err == nil && tok == "" {
		err = fmt.Errorf("no DigitalOcean API token in the credentials")
	}
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", r.Name, err)
	}
	return New(Options{Endpoint: r.Endpoint, Token: tok, UserAgent: env.UserAgent, Logger: env.Logger})
}

// splitRepository: "my-registry/team/app" is registry my-registry,
// repository team/app.
func splitRepository(repo string) (string, string, error) {
	reg, name, ok := strings.Cut(repo, "/")
	if !ok || reg == "" || name == "" {
		return "", "", fmt.Errorf("repository %q: DigitalOcean repositories are <registry>/<repository>", repo)
	}
	return reg, name, nil
}

// repoPath is the API path of a repository; "/" is encoded as %2F.
func repoPath(repo string) (string, error) {
	reg, name, err := splitRepository(repo)
	if err != nil {
		return "", err
	}
	return "/v2/registries/" + url.PathEscape(reg) + "/repositories/" + url.PathEscape(name), nil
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

// pages walks a listing following links.pages.next on the same origin.
func (a *Adapter) pages(ctx context.Context, path string, key string, item func(json.RawMessage) error) error {
	u, err := a.url(path, url.Values{"per_page": {strconv.Itoa(a.pageSize)}})
	if err != nil {
		return err
	}
	for n := 0; u != nil; n++ {
		if n == maxPages {
			return fmt.Errorf("GET %s: more than %d pages", path, maxPages)
		}
		var page map[string]json.RawMessage
		if err := a.client.GetJSON(ctx, u, &page); err != nil {
			return err
		}
		if err := eachItem(page[key], item); err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
		if u, err = next(u, page["links"]); err != nil {
			return fmt.Errorf("GET %s: %w", path, err)
		}
	}
	return nil
}

func eachItem(raw json.RawMessage, item func(json.RawMessage) error) error {
	var items []json.RawMessage
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &items); err != nil {
			return err
		}
	}
	for _, it := range items {
		if err := item(it); err != nil {
			return err
		}
	}
	return nil
}

func next(cur *url.URL, links json.RawMessage) (*url.URL, error) {
	var l struct {
		Pages struct {
			Next string `json:"next"`
		} `json:"pages"`
	}
	if len(links) == 0 || json.Unmarshal(links, &l) != nil || l.Pages.Next == "" {
		return nil, nil
	}
	u, err := cur.Parse(l.Pages.Next)
	if err != nil {
		return nil, err
	}
	if u.Scheme != cur.Scheme || u.Host != cur.Host {
		return nil, fmt.Errorf("pagination points to another origin (%s://%s)", u.Scheme, u.Host)
	}
	return u, nil
}

// ListRepositories lists every repository of every registry the token sees.
func (a *Adapter) ListRepositories(ctx context.Context) ([]string, error) {
	var regs []string
	err := a.pages(ctx, "/v2/registries", "registries", func(raw json.RawMessage) error {
		var r struct {
			Name string `json:"name"`
		}
		err := json.Unmarshal(raw, &r)
		regs = append(regs, r.Name)
		return err
	})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, reg := range regs {
		err := a.pages(ctx, "/v2/registries/"+url.PathEscape(reg)+"/repositoriesV2", "repositories", func(raw json.RawMessage) error {
			var r struct {
				Name string `json:"name"`
			}
			err := json.Unmarshal(raw, &r)
			out = append(out, reg+"/"+r.Name)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// manifest is one entry of .../digests.
type manifest struct {
	Digest    string    `json:"digest"`
	Tags      []string  `json:"tags"`
	UpdatedAt time.Time `json:"updated_at"`
	SizeBytes int64     `json:"compressed_size_bytes"`
}

// ListManifests lists every manifest (DOCR's API lists untagged ones too)
// and walks the graph from all of them on the registry for structure.
// DOCR records only updated_at: it is both created and updated, and the
// date of every tag. There is no pull date.
func (a *Adapter) ListManifests(ctx context.Context, repo string) ([]core.Manifest, error) {
	path, err := repoPath(repo)
	if err != nil {
		return nil, err
	}
	var recs []oci.Record
	err = a.pages(ctx, path+"/digests", "manifests", func(raw json.RawMessage) error {
		var m manifest
		if err := json.Unmarshal(raw, &m); err != nil {
			return err
		}
		at := known(m.UpdatedAt)
		r := oci.Record{Digest: core.Digest(m.Digest), Created: at, Updated: at, SizeBytes: m.SizeBytes}
		for _, t := range m.Tags {
			r.Tags = append(r.Tags, core.Tag{Name: t, Created: at, Updated: at})
		}
		recs = append(recs, r)
		return nil
	})
	if errors.Is(err, rest.ErrNotFound) {
		return nil, fmt.Errorf("%s: %w", repo, providers.ErrRepositoryNotFound)
	}
	if err != nil {
		return nil, err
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
	providers.MarkSignatureTags(ms)
	return ms, nil
}

func known(t time.Time) time.Time {
	if t.Unix() <= 0 {
		return time.Time{}
	}
	return t.UTC()
}
