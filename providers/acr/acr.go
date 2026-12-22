// Package acr is the Azure Container Registry adapter (tidekeeper-acr).
// Identity uses azidentity and azcontainerregistry's token exchange only
// (ADR 0004); listing uses the documented /acr/v1 REST API and deletion the
// OCI Distribution API, both over the oci adapter's authenticated client.
// Facts and sources: docs/providers/acr.md.
package acr

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/containers/azcontainerregistry"
	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

// apiVersion of the ACR data-plane REST API (stable 2021-07-01 OpenAPI).
const apiVersion = "2021-07-01"

// Options configure an Adapter directly (tests); Factory builds them from
// the configuration.
type Options struct {
	Endpoint       string // <name>.azurecr.io
	PlainHTTP      bool   // tests only
	Credential     orasauth.Credential
	CredentialFunc orasauth.CredentialFunc
	Transport      http.RoundTripper
	UserAgent      string
	Logger         *slog.Logger
	// PageSize is the n parameter of /acr/v1 listings (default 100).
	PageSize             int
	BlockedRealmPrefixes []netip.Prefix // tests only
}

// Adapter implements providers.Provider for one ACR registry.
type Adapter struct {
	reg      *oci.Adapter
	log      *slog.Logger
	pageSize int
}

var _ providers.Provider = (*Adapter)(nil)

// New builds an adapter.
func New(o Options) (*Adapter, error) {
	reg, err := oci.New(oci.Options{
		Endpoint: o.Endpoint, PlainHTTP: o.PlainHTTP, Credential: o.Credential, CredentialFunc: o.CredentialFunc,
		Transport: o.Transport, UserAgent: o.UserAgent, Logger: o.Logger, BlockedRealmPrefixes: o.BlockedRealmPrefixes,
	})
	if err != nil {
		return nil, err
	}
	log := o.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	size := o.PageSize
	if size <= 0 {
		size = 100
	}
	return &Adapter{reg: reg, log: log, pageSize: size}, nil
}

// Factory builds the adapter for a configured registry (providers.Factory).
func Factory(r *config.Registry, env providers.Env) (providers.Provider, error) {
	o := Options{Endpoint: r.Endpoint, UserAgent: env.UserAgent, Logger: env.Logger}
	if entraAuthTypes[r.AuthRef.AuthType] {
		fn, err := entraCredentialFunc(r, env, "https://"+r.Endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("registry %s: %w", r.Name, err)
		}
		o.CredentialFunc = fn
		return New(o)
	}
	cred, err := nativeCredential(r.AuthRef, env)
	if err != nil {
		return nil, fmt.Errorf("registry %s: %w", r.Name, err)
	}
	o.Credential = cred
	return New(o)
}

// entraCredentialFunc wires azidentity and the ACR exchange. transport
// overrides azcore's HTTP client (tests).
func entraCredentialFunc(r *config.Registry, env providers.Env, loginURL string, transport policy.Transporter) (orasauth.CredentialFunc, error) {
	opts := azcore.ClientOptions{Cloud: cloudFor(r.Endpoint)}
	if transport != nil {
		opts.Transport = transport
	}
	cred, err := entraCredential(r.AuthRef, env.Secrets, opts)
	if err != nil {
		return nil, err
	}
	ex, err := azcontainerregistry.NewAuthenticationClient(loginURL, &azcontainerregistry.AuthenticationClientOptions{ClientOptions: opts})
	if err != nil {
		return nil, err
	}
	src := &entraSource{cred: cred, exchange: ex, host: r.Endpoint, now: time.Now}
	return src.credential, nil
}

// nativeCredential handles registry-native credentials. A scope-map token is
// a user name (the token name) and a password (docs/providers/acr.md §8).
func nativeCredential(a config.AuthRef, env providers.Env) (orasauth.Credential, error) {
	switch a.AuthType {
	case "static-token":
		pw, err := env.Secrets.Role(a, "token")
		if err != nil {
			return orasauth.EmptyCredential, err
		}
		user, err := env.Secrets.ParamOrRole(a, "username")
		return orasauth.Credential{Username: user, Password: pw}, err
	case "basic":
		cred, _, err := oci.Credential(a, "", env.Secrets)
		return cred, err
	default:
		return orasauth.EmptyCredential, fmt.Errorf("authType %q is not supported by the acr adapter", a.AuthType)
	}
}
