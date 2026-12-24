// Package gar is the Google Artifact Registry adapter (tidekeeper-gar),
// including gcr.io repositories hosted on Artifact Registry. Identity uses
// golang.org/x/oauth2/google only (ADR 0004); versions, tags, deletion,
// untag and the permission check use the Artifact Registry REST API v1;
// the manifest graph, tag resolution and usage snapshots use the Docker
// endpoint (<location>-docker.pkg.dev, gcr.io) through the oci adapter.
// Facts and sources: docs/providers/gar.md; decisions: ADR 0043.
package gar

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"golang.org/x/oauth2"
	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

// scope of every Artifact Registry call.
const scope = "https://www.googleapis.com/auth/cloud-platform"

// gcrLocations maps gcr.io hosts to their Artifact Registry location; the
// repository is named after the host (docs/providers/gar.md §2).
var gcrLocations = map[string]string{"gcr.io": "us", "us.gcr.io": "us", "eu.gcr.io": "europe", "asia.gcr.io": "asia"}

// Options configure an Adapter directly (tests); Factory builds them from
// the configuration.
type Options struct {
	Endpoint  string // <location>-docker.pkg.dev or [us.|eu.|asia.]gcr.io
	PlainHTTP bool   // tests only
	// Location overrides the location derived from Endpoint (tests).
	Location  string
	APIBase   string // default https://artifactregistry.googleapis.com/v1
	Tokens    oauth2.TokenSource
	Transport http.RoundTripper
	UserAgent string
	Logger    *slog.Logger
	PageSize  int // default and maximum 1000
	Sleep     func(time.Duration) <-chan time.Time
	// OperationPoll is the wait between polls of a delete operation.
	OperationPoll time.Duration
}

// Adapter implements providers.Provider for one Artifact Registry host.
type Adapter struct {
	reg      *oci.Adapter
	client   *rest.Client
	apiBase  string
	host     string
	location string
	gcr      bool
	pageSize int
	sleep    func(time.Duration) <-chan time.Time
	poll     time.Duration
	log      *slog.Logger
}

var (
	_ providers.Provider      = (*Adapter)(nil)
	_ providers.Prober        = (*Adapter)(nil)
	_ providers.TagResolver   = (*Adapter)(nil)
	_ providers.ArtifactStore = (*Adapter)(nil)
)

// New builds an adapter.
func New(o Options) (*Adapter, error) {
	host := o.Endpoint
	loc, gcr, err := locationOf(host, o.Location)
	if err != nil {
		return nil, err
	}
	if o.Tokens == nil {
		return nil, fmt.Errorf("no token source")
	}
	tokens := oauth2.ReuseTokenSource(nil, o.Tokens)
	reg, err := oci.New(oci.Options{
		Endpoint: host, PlainHTTP: o.PlainHTTP, Transport: o.Transport, UserAgent: o.UserAgent, Logger: o.Logger,
		// The Docker endpoint takes the access token as a password for
		// the user "oauth2accesstoken" (docs/providers/gar.md §8).
		CredentialFunc: func(context.Context, string) (orasauth.Credential, error) {
			t, err := tokens.Token()
			if err != nil {
				return orasauth.EmptyCredential, err
			}
			return orasauth.Credential{Username: "oauth2accesstoken", Password: t.AccessToken}, nil
		},
	})
	if err != nil {
		return nil, err
	}
	a := &Adapter{
		reg: reg, apiBase: strings.TrimSuffix(o.APIBase, "/"), host: host, location: loc, gcr: gcr,
		pageSize: o.PageSize, sleep: o.Sleep, poll: o.OperationPoll, log: o.Logger,
	}
	a.defaults()
	a.client = &rest.Client{
		HTTP: rest.NewHTTPClient(o.Transport),
		Authorize: func(_ context.Context, r *http.Request) error {
			t, err := tokens.Token()
			if err != nil {
				return fmt.Errorf("google credentials: %w", err)
			}
			t.SetAuthHeader(r)
			return nil
		},
		Header: http.Header{"Accept": {"application/json"}}, UserAgent: o.UserAgent, Logger: o.Logger,
		Message: googleMessage, Sleep: o.Sleep,
	}
	return a, nil
}

func (a *Adapter) defaults() {
	if a.apiBase == "" {
		a.apiBase = "https://artifactregistry.googleapis.com/v1"
	}
	if a.pageSize <= 0 || a.pageSize > 1000 {
		a.pageSize = 1000
	}
	if a.sleep == nil {
		a.sleep = time.After
	}
	if a.poll <= 0 {
		a.poll = 2 * time.Second
	}
	if a.log == nil {
		a.log = slog.New(slog.DiscardHandler)
	}
}

// locationOf derives the Artifact Registry location from the endpoint.
func locationOf(host, override string) (string, bool, error) {
	loc, gcr := gcrLocations[host]
	if !gcr {
		loc = strings.TrimSuffix(host, "-docker.pkg.dev")
		if loc == host {
			loc = ""
		}
	}
	if override != "" {
		loc = override
	}
	if loc == "" {
		return "", false, fmt.Errorf("endpoint %q: want <location>-docker.pkg.dev or [us.|eu.|asia.]gcr.io", host)
	}
	return loc, gcr, nil
}

// googleMessage reads {"error":{"message":…,"status":…}}.
func googleMessage(b []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
		} `json:"error"`
	}
	if err := json.Unmarshal(b, &e); err != nil || e.Error.Message == "" {
		return ""
	}
	return e.Error.Status + ": " + e.Error.Message
}

// Factory builds the adapter for a configured registry (providers.Factory).
func Factory(r *config.Registry, env providers.Env) (providers.Provider, error) {
	ts, err := tokenSource(context.Background(), r.AuthRef, env)
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", r.Name, err)
	}
	return New(Options{Endpoint: r.Endpoint, Tokens: ts, UserAgent: env.UserAgent, Logger: env.Logger})
}
