// Package harbor is the Harbor and OVHcloud Managed Private Registry adapter
// (tidekeeper-harbor). Listing, deletion, untag and the permission check use
// the Harbor REST API (/api/v2.0) with HTTP basic auth (a robot account);
// tag resolution, the clock and usage snapshots use the OCI Distribution API
// through the oci adapter. Standard library only. Facts and sources:
// docs/providers/harbor.md.
package harbor

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

// Options configure an Adapter directly (tests); Factory builds them from
// the configuration.
type Options struct {
	Endpoint           string // host[:port]
	PlainHTTP          bool
	Username, Password string
	Transport          http.RoundTripper // TLS or test transport
	UserAgent          string
	Logger             *slog.Logger
	// PageSize of Harbor listings (default and maximum 100).
	PageSize int
}

// Adapter implements providers.Provider for one Harbor instance.
type Adapter struct {
	reg        *oci.Adapter
	api        *http.Client
	base       string // scheme://host/api/v2.0
	user, pass string
	userAgent  string
	log        *slog.Logger
	pageSize   int
}

var (
	_ providers.Provider      = (*Adapter)(nil)
	_ providers.Prober        = (*Adapter)(nil)
	_ providers.TagResolver   = (*Adapter)(nil)
	_ providers.ArtifactStore = (*Adapter)(nil)
)

// New builds an adapter.
func New(o Options) (*Adapter, error) {
	reg, err := oci.New(oci.Options{
		Endpoint: o.Endpoint, PlainHTTP: o.PlainHTTP, Transport: o.Transport,
		Credential: orasauth.Credential{Username: o.Username, Password: o.Password},
		UserAgent:  o.UserAgent, Logger: o.Logger,
	})
	if err != nil {
		return nil, err
	}
	log := o.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	size := o.PageSize
	if size <= 0 || size > 100 {
		size = 100
	}
	transport := o.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	return &Adapter{
		reg: reg, base: reg.BaseURL() + "/api/v2.0", user: o.Username, pass: o.Password,
		userAgent: o.UserAgent, log: log, pageSize: size,
		api: &http.Client{
			Transport: transport, Timeout: 2 * time.Minute,
			// Basic credentials must not follow a redirect to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Factory builds the adapter for a configured registry (providers.Factory).
// Every Harbor auth type is a username and a secret sent as basic auth:
// a robot account (preferred), an OIDC user's CLI secret, or a local user.
func Factory(r *config.Registry, env providers.Env) (providers.Provider, error) {
	user, err := env.Secrets.ParamOrRole(r.AuthRef, "username")
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", r.Name, err)
	}
	pass, err := env.Secrets.Role(r.AuthRef, "password")
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", r.Name, err)
	}
	transport, plain, err := oci.TransportFor(r, env)
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", r.Name, err)
	}
	return New(Options{
		Endpoint: r.Endpoint, PlainHTTP: plain, Username: user, Password: pass, Transport: transport,
		UserAgent: env.UserAgent, Logger: env.Logger,
	})
}

// splitRepository separates the Harbor project from the repository inside
// it: "team-a/web/frontend" is project team-a, repository web/frontend.
func splitRepository(repo string) (string, string, error) {
	project, name, ok := strings.Cut(repo, "/")
	if !ok || project == "" || name == "" {
		return "", "", fmt.Errorf("repository %q: Harbor repositories are <project>/<name>", repo)
	}
	return project, name, nil
}
