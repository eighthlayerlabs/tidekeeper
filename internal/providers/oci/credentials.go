package oci

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

// Credential turns an OCI-style authRef (anonymous, basic, static-token,
// docker-config, client-cert) into registry credentials and, for
// client-cert, a TLS client certificate. Other providers reuse it for their
// registry-native credentials.
func Credential(a config.AuthRef, endpoint string, s auth.Resolver) (orasauth.Credential, *tls.Certificate, error) {
	return credential(a, endpoint, s)
}

// credential implements Credential. Secret values never leave this function
// except inside the returned structures.
func credential(a config.AuthRef, endpoint string, s auth.Resolver) (orasauth.Credential, *tls.Certificate, error) {
	switch a.AuthType {
	case "anonymous":
		return orasauth.EmptyCredential, nil, nil
	case "basic":
		return basicCredential(a, s)
	case "static-token":
		tok, err := s.Role(a, "token")
		return orasauth.Credential{AccessToken: tok}, nil, err
	case "docker-config":
		raw, err := s.Role(a, "config")
		if err != nil {
			return orasauth.EmptyCredential, nil, err
		}
		cred, err := dockerConfigCredential([]byte(raw), endpoint)
		return cred, nil, err
	case "client-cert":
		cert, err := clientCert(a, s)
		return orasauth.EmptyCredential, cert, err
	default:
		return orasauth.EmptyCredential, nil, fmt.Errorf("authType %q is not supported by the oci adapter", a.AuthType)
	}
}

func basicCredential(a config.AuthRef, s auth.Resolver) (orasauth.Credential, *tls.Certificate, error) {
	user, err := s.ParamOrRole(a, "username")
	if err != nil {
		return orasauth.EmptyCredential, nil, err
	}
	pw, err := s.Role(a, "password")
	return orasauth.Credential{Username: user, Password: pw}, nil, err
}

func clientCert(a config.AuthRef, s auth.Resolver) (*tls.Certificate, error) {
	certPEM, err := s.Role(a, "cert")
	if err != nil {
		return nil, err
	}
	keyPEM, err := s.Role(a, "key")
	if err != nil {
		return nil, err
	}
	cert, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		// The error text does not include key material.
		return nil, fmt.Errorf("client certificate: %w", err)
	}
	return &cert, nil
}

// dockerConfig is the subset of ~/.docker/config.json that holds inline
// credentials. Credential helpers need external executables, absent from the
// distroless images, so they are rejected rather than silently ignored.
type dockerConfig struct {
	Auths       map[string]dockerAuth `json:"auths"`
	CredsStore  string                `json:"credsStore"`
	CredHelpers map[string]string     `json:"credHelpers"`
}

type dockerAuth struct {
	Auth          string `json:"auth"`
	Username      string `json:"username"`
	Password      string `json:"password"`
	IdentityToken string `json:"identitytoken"`
	RegistryToken string `json:"registrytoken"`
}

var errNoDockerAuth = errors.New("docker config has no inline credentials for this registry")

// dockerConfigCredential finds the entry for endpoint. Keys may carry a scheme
// or path ("https://host/v1/"), as docker login writes them.
func dockerConfigCredential(raw []byte, endpoint string) (orasauth.Credential, error) {
	var cfg dockerConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return orasauth.EmptyCredential, fmt.Errorf("docker config: invalid JSON")
	}
	for key, e := range cfg.Auths {
		if dockerConfigHost(key) == strings.ToLower(endpoint) {
			return dockerEntry(e)
		}
	}
	if _, ok := cfg.CredHelpers[endpoint]; ok || cfg.CredsStore != "" {
		return orasauth.EmptyCredential, fmt.Errorf("%w: credential helpers (credsStore/credHelpers) are not supported; use inline auths", errNoDockerAuth)
	}
	return orasauth.EmptyCredential, fmt.Errorf("%w (%s)", errNoDockerAuth, endpoint)
}

func dockerConfigHost(key string) string {
	k := strings.ToLower(key)
	if i := strings.Index(k, "://"); i >= 0 {
		k = k[i+3:]
	}
	if i := strings.IndexByte(k, '/'); i >= 0 {
		k = k[:i]
	}
	return k
}

func dockerEntry(e dockerAuth) (orasauth.Credential, error) {
	switch {
	case e.RegistryToken != "":
		return orasauth.Credential{AccessToken: e.RegistryToken}, nil
	case e.IdentityToken != "":
		return orasauth.Credential{RefreshToken: e.IdentityToken}, nil
	case e.Auth != "":
		dec, err := base64.StdEncoding.DecodeString(e.Auth)
		if err != nil {
			return orasauth.EmptyCredential, fmt.Errorf("docker config: auth is not valid base64")
		}
		user, pw, ok := strings.Cut(string(dec), ":")
		if !ok {
			return orasauth.EmptyCredential, fmt.Errorf("docker config: auth is not user:password")
		}
		return orasauth.Credential{Username: user, Password: pw}, nil
	case e.Username != "" && e.Password != "":
		return orasauth.Credential{Username: e.Username, Password: e.Password}, nil
	default:
		return orasauth.EmptyCredential, errNoDockerAuth
	}
}
