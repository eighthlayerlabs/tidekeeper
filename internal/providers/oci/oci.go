// Package oci is the generic OCI Distribution adapter (tidekeeper-oci). It
// speaks only the OCI Distribution Specification v1.1 through oras-go
// (ADR 0020), plus the de-facto /v2/_catalog when no repository list is
// configured. Facts and sources: docs/providers/oci.md.
package oci

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"time"

	"oras.land/oras-go/v2/registry/remote"
	orasauth "oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/retry"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// Options configure an Adapter. Credential and TLS come from the authRef and
// transport settings (Factory) or directly from tests.
type Options struct {
	Endpoint   string // host[:port]
	PlainHTTP  bool
	TLS        *tls.Config
	Credential orasauth.Credential
	// CredentialFunc, when set, replaces Credential: it is called whenever a
	// token is needed, so credentials that expire (ACR refresh tokens) can be
	// renewed during a run.
	CredentialFunc orasauth.CredentialFunc
	// ClientID identifies tidekeeper in OAuth2 token requests (default "tidekeeper").
	ClientID  string
	UserAgent string
	Logger    *slog.Logger
	// Transport overrides the base HTTP transport (tests). Retries wrap it.
	Transport http.RoundTripper
	// Concurrency bounds parallel requests within one repository (default 8).
	Concurrency int
	// DiscoverReferrers asks the referrers API (or its tag-schema fallback)
	// for the referrers of every listed manifest, so signatures and SBOMs
	// without a tag are listed too (ADR 0048). Adapters whose provider API
	// already lists every manifest leave it off.
	DiscoverReferrers bool
	// BlockedRealmPrefixes overrides oras-go's token-realm SSRF denylist
	// (nil keeps the default: loopback, link-local, cloud metadata). Tests only.
	BlockedRealmPrefixes []netip.Prefix
}

// Adapter implements providers.Provider for one registry endpoint.
type Adapter struct {
	endpoint    string
	plainHTTP   bool
	tls         *tls.Config
	client      *orasauth.Client
	log         *slog.Logger
	concurrency int
	referrers   bool
}

var _ providers.Provider = (*Adapter)(nil)

// New builds an adapter.
func New(o Options) (*Adapter, error) {
	if o.Endpoint == "" {
		return nil, fmt.Errorf("oci: endpoint is required")
	}
	base := o.Transport
	if base == nil {
		base = newTransport(o.TLS)
	}
	ua := o.UserAgent
	if ua == "" {
		ua = "tidekeeper"
	}
	log := o.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	conc := o.Concurrency
	if conc <= 0 {
		conc = 8
	}
	credFunc := o.CredentialFunc
	if credFunc == nil {
		credFunc = orasauth.StaticCredential(o.Endpoint, o.Credential)
	}
	clientID := o.ClientID
	if clientID == "" {
		clientID = "tidekeeper"
	}
	client := &orasauth.Client{
		Client:     &http.Client{Transport: retry.NewTransport(base)},
		Header:     http.Header{"User-Agent": {ua}},
		Credential: credFunc,
		Cache:      orasauth.NewCache(),
		ClientID:   clientID,

		BlockedRealmPrefixes: o.BlockedRealmPrefixes,
	}
	return &Adapter{endpoint: o.Endpoint, plainHTTP: o.PlainHTTP, tls: o.TLS, client: client, log: log, concurrency: conc, referrers: o.DiscoverReferrers}, nil
}

// Factory builds the adapter for a configured registry (providers.Factory).
func Factory(r *config.Registry, env providers.Env) (providers.Provider, error) {
	cred, cert, err := credential(r.AuthRef, r.Endpoint, env.Secrets)
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", r.Name, err)
	}
	o := Options{Endpoint: r.Endpoint, Credential: cred, UserAgent: env.UserAgent, Logger: env.Logger, DiscoverReferrers: true}
	if t := r.Transport; t != nil && t.PlainHTTP != nil {
		o.PlainHTTP = true
	} else {
		o.TLS, err = tlsConfig(r.Transport, cert, env)
		if err != nil {
			return nil, fmt.Errorf("registry %s: %w", r.Name, err)
		}
	}
	return New(o)
}

// TransportFor tells adapters with their own REST client (Harbor) how to
// reach a registry: plain HTTP when acknowledged, otherwise TLS with the
// system roots plus transport.caFile.
func TransportFor(r *config.Registry, env providers.Env) (http.RoundTripper, bool, error) {
	if t := r.Transport; t != nil && t.PlainHTTP != nil {
		return newTransport(nil), true, nil
	}
	tc, err := tlsConfig(r.Transport, nil, env)
	if err != nil {
		return nil, false, err
	}
	return newTransport(tc), false, nil
}

// tlsConfig trusts the system roots plus transport.caFile and presents the
// client certificate when the authType is client-cert.
func tlsConfig(t *config.Transport, cert *tls.Certificate, env providers.Env) (*tls.Config, error) {
	c := &tls.Config{MinVersion: tls.VersionTLS12}
	if cert != nil {
		c.Certificates = []tls.Certificate{*cert}
	}
	if t == nil || t.CAFile == "" {
		return c, nil
	}
	pem, err := env.Secrets.File(t.CAFile)
	if err != nil {
		return nil, fmt.Errorf("transport.caFile: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("transport.caFile %s: no PEM certificate found", t.CAFile)
	}
	c.RootCAs = pool
	return c, nil
}

// newTransport is http.DefaultTransport's configuration with explicit
// timeouts; request deadlines come from the context.
func newTransport(tc *tls.Config) *http.Transport {
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		TLSClientConfig:       tc,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		MaxIdleConnsPerHost:   16,
	}
}

// Do sends a request through the authenticated, retrying client. Provider
// adapters use it for their REST APIs on the same host (e.g. ACR /acr/v1):
// Bearer challenges on those endpoints are answered like registry ones.
func (a *Adapter) Do(req *http.Request) (*http.Response, error) {
	return a.client.Do(req)
}

// BaseURL returns the registry's scheme and host.
func (a *Adapter) BaseURL() string {
	if a.plainHTTP {
		return "http://" + a.endpoint
	}
	return "https://" + a.endpoint
}

// repository returns an oras repository handle for name.
func (a *Adapter) repository(name string) (*remote.Repository, error) {
	r, err := remote.NewRepository(a.endpoint + "/" + name)
	if err != nil {
		return nil, fmt.Errorf("repository %q: %w", name, err)
	}
	r.Client, r.PlainHTTP = a.client, a.plainHTTP
	r.HandleWarning = func(w remote.Warning) {
		a.log.Warn("registry warning", "registry.host", a.endpoint, "repository", name, "warning", w.Text)
	}
	return r, nil
}

// registry returns an oras registry handle (catalog).
func (a *Adapter) registry() (*remote.Registry, error) {
	r, err := remote.NewRegistry(a.endpoint)
	if err != nil {
		return nil, fmt.Errorf("registry %q: %w", a.endpoint, err)
	}
	r.Client, r.PlainHTTP = a.client, a.plainHTTP
	return r, nil
}
