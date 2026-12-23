// Package ghcr is the GitHub Container Registry adapter (tidekeeper-ghcr).
// Package versions (ID, dates, tags) and deletion use the GitHub REST API;
// the manifest graph (index children, subjects, media types), tag
// resolution and usage snapshots use the OCI Distribution API on ghcr.io
// through the oci adapter. Standard library only. Facts and sources:
// docs/providers/ghcr.md; decisions: ADR 0043.
package ghcr

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

// apiVersion pins the GitHub REST API version (docs/providers/ghcr.md §1).
const apiVersion = "2026-03-10"

// Options configure an Adapter directly (tests); Factory builds them from
// the configuration.
type Options struct {
	Endpoint  string // ghcr.io
	PlainHTTP bool   // tests only
	APIBase   string // default https://api.github.com
	Token     string // classic PAT or GITHUB_TOKEN
	// Username for the registry login on ghcr.io; GitHub ignores its value.
	Username  string
	Transport http.RoundTripper // tests
	UserAgent string
	Logger    *slog.Logger
	PageSize  int // default and maximum 100
	// Sleep waits before retrying a rate-limited call (tests replace it).
	Sleep func(time.Duration) <-chan time.Time
}

// Adapter implements providers.Provider for GHCR.
type Adapter struct {
	reg       *oci.Adapter
	client    *rest.Client
	apiBase   string
	token     string
	userAgent string
	log       *slog.Logger
	pageSize  int
	sleep     func(time.Duration) <-chan time.Time

	mu       sync.Mutex
	owners   map[string]string                // owner -> "orgs" or "users"
	versions map[string]map[core.Digest]int64 // repo -> digest -> version ID (last listing)
}

var (
	_ providers.Provider      = (*Adapter)(nil)
	_ providers.Prober        = (*Adapter)(nil)
	_ providers.TagResolver   = (*Adapter)(nil)
	_ providers.ArtifactStore = (*Adapter)(nil)
)

// New builds an adapter.
func New(o Options) (*Adapter, error) {
	user := o.Username
	if user == "" {
		user = "tidekeeper"
	}
	reg, err := oci.New(oci.Options{
		Endpoint: o.Endpoint, PlainHTTP: o.PlainHTTP, Transport: o.Transport,
		Credential: orasauth.Credential{Username: user, Password: o.Token},
		UserAgent:  o.UserAgent, Logger: o.Logger,
	})
	if err != nil {
		return nil, err
	}
	a := &Adapter{
		reg: reg, apiBase: strings.TrimSuffix(o.APIBase, "/"), token: o.Token, userAgent: o.UserAgent,
		log: o.Logger, pageSize: o.PageSize, sleep: o.Sleep,
		owners: map[string]string{}, versions: map[string]map[core.Digest]int64{},
	}
	if a.apiBase == "" {
		a.apiBase = "https://api.github.com"
	}
	if a.log == nil {
		a.log = slog.New(slog.DiscardHandler)
	}
	if a.pageSize <= 0 || a.pageSize > 100 {
		a.pageSize = 100
	}
	if a.sleep == nil {
		a.sleep = time.After
	}
	a.client = a.newClient(o.Transport)
	return a, nil
}

// Factory builds the adapter for a configured registry (providers.Factory).
// The only documented credential is a token: a classic PAT
// (read:packages, delete:packages) or GITHUB_TOKEN in Actions.
func Factory(r *config.Registry, env providers.Env) (providers.Provider, error) {
	tok, err := env.Secrets.Role(r.AuthRef, "token")
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", r.Name, err)
	}
	return New(Options{
		Endpoint: r.Endpoint, Token: tok, Username: r.AuthRef.Params["username"],
		UserAgent: env.UserAgent, Logger: env.Logger,
	})
}

// splitRepository separates the owner (user or organization) from the
// package name: "example-org/tools/cli" is owner example-org, package
// tools/cli.
func splitRepository(repo string) (string, string, error) {
	owner, pkg, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || pkg == "" {
		return "", "", fmt.Errorf("repository %q: GHCR repositories are <owner>/<package>", repo)
	}
	return owner, pkg, nil
}
