// Package kube is tidekeeper's minimal Kubernetes API client (ADR 0005): the
// standard library only: read calls (version, SelfSubjectAccessReview,
// list), create and update for the run Lease (ADR 0015), and the
// authentication methods of the cluster allowlist. It never reads Secrets.
package kube

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

// In-cluster ServiceAccount files and environment (Kubernetes conventions).
const (
	saDir      = "/var/run/secrets/kubernetes.io/serviceaccount"
	saToken    = saDir + "/token"
	saCA       = saDir + "/ca.crt"
	envSvcHost = "KUBERNETES_SERVICE_HOST"
	envSvcPort = "KUBERNETES_SERVICE_PORT"
)

// ErrUnsupportedAuth is returned for cluster authentication that is not supported.
var ErrUnsupportedAuth = errors.New("cluster authentication method not supported")

// Config is everything needed to talk to one API server.
type Config struct {
	Server *url.URL
	TLS    *tls.Config
	// Token returns the bearer token for each request (re-read, so rotated
	// ServiceAccount tokens are picked up); nil when using a client certificate.
	Token func() (string, error)
}

// Env gives access to secrets and the process environment; tests replace
// the in-cluster paths.
type Env struct {
	Secrets               auth.Resolver
	LookupEnv             func(string) (string, bool)
	ReadFile              func(string) ([]byte, error)
	SATokenPath, SACAPath string // default: the in-cluster ServiceAccount files
	// HTTP reaches the cloud token endpoints of workload-identity (ADR 0050);
	// default: no redirects, 15 s timeout.
	HTTP *http.Client
	Now  func() time.Time // default time.Now
}

func (e Env) withDefaults() Env {
	if e.LookupEnv == nil {
		e.LookupEnv = os.LookupEnv
	}
	if e.ReadFile == nil {
		e.ReadFile = os.ReadFile
	}
	if e.SATokenPath == "" {
		e.SATokenPath, e.SACAPath = saToken, saCA
	}
	if e.HTTP == nil {
		e.HTTP = &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	if e.Now == nil {
		e.Now = time.Now
	}
	return e
}

// ConfigFor builds the client configuration of an allowlisted cluster.
func ConfigFor(cl config.Cluster, e Env) (Config, error) {
	e = e.withDefaults()
	if cl.InCluster {
		return inClusterConfig(e)
	}
	server, err := url.Parse(cl.Endpoint)
	if err != nil || server.Scheme != "https" || server.Host == "" {
		return Config{}, fmt.Errorf("cluster %s: endpoint must be an https URL", cl.Name)
	}
	roots, err := rootsFrom(e.Secrets.File, cl.CAFile, nil)
	if err != nil {
		return Config{}, fmt.Errorf("cluster %s: %w", cl.Name, err)
	}
	c := Config{Server: server, TLS: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}
	if err := applyAuth(&c, cl, e); err != nil {
		return Config{}, fmt.Errorf("cluster %s: %w", cl.Name, err)
	}
	return c, nil
}

func inClusterConfig(e Env) (Config, error) {
	host, ok1 := e.LookupEnv(envSvcHost)
	port, ok2 := e.LookupEnv(envSvcPort)
	if !ok1 || !ok2 || host == "" || port == "" {
		return Config{}, errors.New("inCluster: not running in a Kubernetes pod (KUBERNETES_SERVICE_HOST/PORT unset)")
	}
	roots, err := rootsFrom(e.ReadFile, e.SACAPath, nil)
	if err != nil {
		return Config{}, fmt.Errorf("inCluster: %w", err)
	}
	server := &url.URL{Scheme: "https", Host: joinHostPort(host, port)}
	return Config{
		Server: server, TLS: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
		Token: func() (string, error) { return readToken(e, e.SATokenPath) },
	}, nil
}

func joinHostPort(host, port string) string {
	if strings.Contains(host, ":") { // IPv6 service address
		return "[" + host + "]:" + port
	}
	return host + ":" + port
}

// applyAuth sets the credentials of a remote cluster.
func applyAuth(c *Config, cl config.Cluster, e Env) error {
	switch cl.Auth.AuthType {
	case "token":
		tok, err := e.Secrets.Role(cl.Auth, "token")
		if err != nil {
			return err
		}
		c.Token = func() (string, error) { return tok, nil }
	case "client-cert":
		return clientCert(c, cl.Auth, e.Secrets)
	case "kubeconfig":
		return fromKubeconfig(c, cl, e)
	case "workload-identity":
		tok, err := cloudToken(cl, e)
		if err != nil {
			return err
		}
		c.Token = tok
	default: // validation rejects anything else
		return fmt.Errorf("%w: %q", ErrUnsupportedAuth, cl.Auth.AuthType)
	}
	return nil
}

func clientCert(c *Config, a config.AuthRef, s auth.Resolver) error {
	cert, err := s.Role(a, "cert")
	if err != nil {
		return err
	}
	key, err := s.Role(a, "key")
	if err != nil {
		return err
	}
	pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
	if err != nil {
		return fmt.Errorf("client certificate: %w", err)
	}
	c.TLS.Certificates = []tls.Certificate{pair}
	return nil
}

// rootsFrom returns the system roots plus a CA file (read with read) and/or
// PEM data; empty arguments add nothing.
func rootsFrom(read func(string) ([]byte, error), caFile string, caPEM []byte) (*x509.CertPool, error) {
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if caFile != "" {
		pem, err := read(caFile)
		if err != nil {
			return nil, fmt.Errorf("CA file: %w", err)
		}
		caPEM = append(caPEM, pem...)
	}
	if len(caPEM) > 0 && !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("CA: no PEM certificate found")
	}
	return pool, nil
}

func readToken(e Env, path string) (string, error) {
	b, err := e.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("ServiceAccount token: %w", err)
	}
	tok := strings.TrimSpace(string(b))
	if tok == "" {
		return "", errors.New("ServiceAccount token: empty")
	}
	return tok, nil
}
