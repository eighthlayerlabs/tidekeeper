// Package dockerhub is the Docker Hub adapter (tidekeeper-dockerhub).
// Tags, dates, platforms and immutability come from the Hub API
// (hub.docker.com, /v2/namespaces); digests and media types from HEAD
// requests on registry-1.docker.io, which, unlike manifest GETs, do not
// count as pulls; deletion is by digest through the registry API. Standard
// library only. Facts and sources: docs/providers/dockerhub.md; decisions:
// ADR 0043.
package dockerhub

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

// registryHost serves the registry API for docker.io.
const registryHost = "registry-1.docker.io"

// hubTokenLifetime: Hub JWTs expire in 10 minutes (docs §1); renew before.
const hubTokenLifetime = 9 * time.Minute

// Options configure an Adapter directly (tests); Factory builds them from
// the configuration.
type Options struct {
	Registry  string // default registry-1.docker.io
	PlainHTTP bool   // tests only
	HubBase   string // default https://hub.docker.com
	// Identifier is the organization (organization access token) or the
	// username (personal access token or password); Secret is the token.
	Identifier, Secret string
	Transport          http.RoundTripper // tests
	UserAgent          string
	Logger             *slog.Logger
	PageSize           int // default 100
	Concurrency        int // parallel HEAD requests (default 4)
	Sleep              func(time.Duration) <-chan time.Time
	Now                func() time.Time
}

// Adapter implements providers.Provider for Docker Hub.
type Adapter struct {
	reg         *oci.Adapter
	client      *rest.Client
	hubBase     string
	id, secret  string
	pageSize    int
	concurrency int
	now         func() time.Time
	log         *slog.Logger
	// noReferrersAPI is set once Hub answers that it has no referrers API,
	// so later repositories do not ask again.
	noReferrersAPI atomic.Bool

	mu      sync.Mutex
	jwt     string
	expires time.Time
}

var (
	_ providers.Provider      = (*Adapter)(nil)
	_ providers.Prober        = (*Adapter)(nil)
	_ providers.TagResolver   = (*Adapter)(nil)
	_ providers.ArtifactStore = (*Adapter)(nil)
)

// New builds an adapter.
func New(o Options) (*Adapter, error) {
	if o.Registry == "" {
		o.Registry = registryHost
	}
	if o.Concurrency <= 0 {
		o.Concurrency = 4
	}
	reg, err := oci.New(oci.Options{
		Endpoint: o.Registry, PlainHTTP: o.PlainHTTP, Transport: o.Transport,
		Credential: orasauth.Credential{Username: o.Identifier, Password: o.Secret},
		UserAgent:  o.UserAgent, Logger: o.Logger, Concurrency: o.Concurrency,
	})
	if err != nil {
		return nil, err
	}
	a := &Adapter{
		reg: reg, hubBase: strings.TrimSuffix(o.HubBase, "/"), id: o.Identifier, secret: o.Secret,
		pageSize: o.PageSize, concurrency: o.Concurrency, now: o.Now, log: o.Logger,
	}
	if a.log == nil {
		a.log = slog.New(slog.DiscardHandler)
	}
	if a.hubBase == "" {
		a.hubBase = "https://hub.docker.com"
	}
	if a.pageSize <= 0 || a.pageSize > 100 {
		a.pageSize = 100
	}
	if a.now == nil {
		a.now = time.Now
	}
	a.client = &rest.Client{
		HTTP: rest.NewHTTPClient(o.Transport), Authorize: a.authorize,
		Header: http.Header{"Accept": {"application/json"}}, UserAgent: o.UserAgent, Logger: o.Logger,
		Message: hubMessage, Sleep: o.Sleep,
	}
	return a, nil
}

// Factory builds the adapter for a configured registry (providers.Factory).
// static-token: an organization access token (params.organization) or a
// personal access token (params.username); basic: username and password.
func Factory(r *config.Registry, env providers.Env) (providers.Provider, error) {
	var id, secret string
	var err error
	switch r.AuthRef.AuthType {
	case "basic":
		if id, err = env.Secrets.ParamOrRole(r.AuthRef, "username"); err == nil {
			secret, err = env.Secrets.Role(r.AuthRef, "password")
		}
	default:
		id = r.AuthRef.Params["organization"]
		if id == "" {
			id, err = env.Secrets.ParamOrRole(r.AuthRef, "username")
		}
		if err == nil {
			secret, err = env.Secrets.Role(r.AuthRef, "token")
		}
	}
	if err == nil && id == "" {
		err = fmt.Errorf("set authRef.params.organization (organization access token) or username (personal access token)")
	}
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", r.Name, err)
	}
	return New(Options{Identifier: id, Secret: secret, UserAgent: env.UserAgent, Logger: env.Logger})
}

// hubMessage reads Hub error bodies ({"message"} or {"detail"}).
func hubMessage(b []byte) string {
	if m := rest.MessageField("message")(b); m != "" {
		return m
	}
	return rest.MessageField("detail")(b)
}

// authorize sets the Hub JWT, exchanging the secret when needed
// (POST /v2/auth/token).
func (a *Adapter) authorize(ctx context.Context, r *http.Request) error {
	if strings.HasSuffix(r.URL.Path, "/v2/auth/token") {
		return nil
	}
	tok, err := a.hubToken(ctx)
	if err != nil {
		return err
	}
	r.Header.Set("Authorization", "Bearer "+tok)
	return nil
}

func (a *Adapter) hubToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.jwt != "" && a.now().Before(a.expires) {
		return a.jwt, nil
	}
	_, tok, err := a.exchange(ctx)
	if err != nil {
		return "", err
	}
	a.jwt, a.expires = tok, a.now().Add(hubTokenLifetime)
	return tok, nil
}

// exchange calls POST /v2/auth/token and returns the server Date too.
func (a *Adapter) exchange(ctx context.Context) (time.Time, string, error) {
	u, err := url.Parse(a.hubBase + "/v2/auth/token")
	if err != nil {
		return time.Time{}, "", err
	}
	resp, err := a.client.Do(ctx, http.MethodPost, u, map[string]string{"identifier": a.id, "secret": a.secret})
	if err != nil {
		return time.Time{}, "", fmt.Errorf("hub token exchange: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := rest.Decode(resp, &out); err != nil {
		return time.Time{}, "", fmt.Errorf("hub token exchange: %w", err)
	}
	if out.AccessToken == "" {
		return time.Time{}, "", fmt.Errorf("hub token exchange: no access_token")
	}
	d, _ := http.ParseTime(resp.Header.Get("Date"))
	return d, out.AccessToken, nil
}

// splitRepository: "example/web" is namespace example, repository web.
func splitRepository(repo string) (string, string, error) {
	ns, name, ok := strings.Cut(repo, "/")
	if !ok || ns == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("repository %q: Docker Hub repositories are <namespace>/<name>", repo)
	}
	return ns, name, nil
}

func (a *Adapter) repoURL(repo, rest string) (*url.URL, error) {
	ns, name, err := splitRepository(repo)
	if err != nil {
		return nil, err
	}
	return url.Parse(a.hubBase + "/v2/namespaces/" + url.PathEscape(ns) + "/repositories/" + url.PathEscape(name) + rest)
}
