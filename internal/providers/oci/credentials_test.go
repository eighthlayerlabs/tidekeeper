package oci

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

func resolver(env map[string]string) auth.Resolver {
	return auth.NewResolver(func(k string) (string, bool) { v, ok := env[k]; return v, ok }, "")
}

func TestCredentialByAuthType(t *testing.T) {
	env := map[string]string{"PW": "pw", "TOK": "tok", "USER": "u2"}
	refs := func(m map[string]string) map[string]config.SecretRef {
		out := map[string]config.SecretRef{}
		for role, v := range m {
			out[role] = config.SecretRef{Env: v}
		}
		return out
	}
	tests := []struct {
		name string
		a    config.AuthRef
		want orasauth.Credential
	}{
		{"anonymous", config.AuthRef{AuthType: "anonymous"}, orasauth.EmptyCredential},
		{"basic", config.AuthRef{AuthType: "basic", Params: map[string]string{"username": "ci"}, SecretRefs: refs(map[string]string{"password": "PW"})}, orasauth.Credential{Username: "ci", Password: "pw"}},
		{"basic secret user", config.AuthRef{AuthType: "basic", SecretRefs: refs(map[string]string{"username": "USER", "password": "PW"})}, orasauth.Credential{Username: "u2", Password: "pw"}},
		{"static-token", config.AuthRef{AuthType: "static-token", SecretRefs: refs(map[string]string{"token": "TOK"})}, orasauth.Credential{AccessToken: "tok"}},
	}
	for _, tt := range tests {
		got, cert, err := credential(tt.a, "registry.example.com", resolver(env))
		if err != nil || got != tt.want || cert != nil {
			t.Errorf("%s: %+v %v", tt.name, got, err)
		}
	}
	if _, _, err := credential(config.AuthRef{AuthType: "basic", Params: map[string]string{"username": "ci"}}, "h", resolver(env)); !errors.Is(err, auth.ErrMissing) {
		t.Fatalf("missing password: %v", err)
	}
	env["DOCKER_CONFIG_JSON"] = `{"auths":{"registry.example.com":{"username":"u","password":"p"}}}`
	dc := config.AuthRef{AuthType: "docker-config", SecretRefs: refs(map[string]string{"config": "DOCKER_CONFIG_JSON"})}
	if got, _, err := credential(dc, "registry.example.com", resolver(env)); err != nil || got.Username != "u" {
		t.Fatalf("docker-config: %+v %v", got, err)
	}
	if _, _, err := credential(config.AuthRef{AuthType: "docker-config"}, "h", resolver(env)); !errors.Is(err, auth.ErrMissing) {
		t.Fatalf("docker-config without secret: %v", err)
	}
	if _, _, err := credential(config.AuthRef{AuthType: "workload-identity"}, "h", resolver(env)); err == nil {
		t.Fatal("unsupported authType must fail")
	}
}

func TestDockerConfig(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString([]byte("ci:p:w"))
	cfg := `{"auths":{
		"https://registry.example.com/v1/":{"auth":"` + b64 + `"},
		"tok.example.com":{"identitytoken":"refresh"},
		"reg.example.com":{"registrytoken":"access"},
		"up.example.com":{"username":"u","password":"p"},
		"empty.example.com":{}},
		"credHelpers":{"helper.example.com":"ecr-login"}}`
	tests := []struct {
		host string
		want orasauth.Credential
		err  bool
	}{
		{"registry.example.com", orasauth.Credential{Username: "ci", Password: "p:w"}, false},
		{"tok.example.com", orasauth.Credential{RefreshToken: "refresh"}, false},
		{"reg.example.com", orasauth.Credential{AccessToken: "access"}, false},
		{"up.example.com", orasauth.Credential{Username: "u", Password: "p"}, false},
		{"empty.example.com", orasauth.EmptyCredential, true},
		{"helper.example.com", orasauth.EmptyCredential, true},
		{"other.example.com", orasauth.EmptyCredential, true},
	}
	for _, tt := range tests {
		got, err := dockerConfigCredential([]byte(cfg), tt.host)
		if got != tt.want || (err != nil) != tt.err {
			t.Errorf("%s: %+v %v", tt.host, got, err)
		}
	}
	if _, err := dockerConfigCredential([]byte(`{`), "h"); err == nil || strings.Contains(err.Error(), "{") {
		t.Fatalf("invalid JSON must fail without echoing content: %v", err)
	}
	if _, err := dockerConfigCredential([]byte(`{"auths":{"h":{"auth":"!!"}}}`), "h"); err == nil {
		t.Fatal("bad base64 must fail")
	}
}

// selfSigned writes a throwaway certificate and key as PEM files.
func selfSigned(t *testing.T, dir string) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tidekeeper-test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certFile, keyFile
}

func TestClientCertAndCAFile(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile := selfSigned(t, dir)
	a := config.AuthRef{AuthType: "client-cert", SecretRefs: map[string]config.SecretRef{"cert": {File: certFile}, "key": {File: keyFile}}}
	_, cert, err := credential(a, "h", auth.NewResolver(nil, dir))
	if err != nil || cert == nil {
		t.Fatalf("%v", err)
	}
	a.SecretRefs["key"] = config.SecretRef{File: certFile}
	if _, _, err := credential(a, "h", auth.NewResolver(nil, dir)); err == nil {
		t.Fatal("mismatched key must fail")
	}

	r := &config.Registry{Name: "lab", Endpoint: "registry.example.com", AuthRef: config.AuthRef{AuthType: "anonymous"}, Transport: &config.Transport{CAFile: "cert.pem"}}
	if _, err := Factory(r, envFor(dir)); err != nil {
		t.Fatalf("CA file: %v", err)
	}
	r.Transport.CAFile = "key.pem"
	if _, err := Factory(r, envFor(dir)); err == nil || !strings.Contains(err.Error(), "no PEM certificate") {
		t.Fatalf("a key is not a CA: %v", err)
	}
}

func envFor(dir string) providers.Env {
	return providers.Env{Secrets: auth.NewResolver(func(k string) (string, bool) { return "pw", k == "PW" }, dir)}
}

// TestFactoryEndToEnd builds adapters from configuration: basic auth over
// loopback plain HTTP, and mTLS with a private CA.
func TestFactoryEndToEnd(t *testing.T) {
	f := newFakeRegistry()
	f.user, f.pw = "ci", "pw"
	f.addImage("app", "", 1, "v1")
	srv := f.start(t)
	r := &config.Registry{
		Name: "lab", Endpoint: strings.TrimPrefix(srv.URL, "http://"),
		AuthRef:   config.AuthRef{AuthType: "basic", Params: map[string]string{"username": "ci"}, SecretRefs: map[string]config.SecretRef{"password": {Env: "PW"}}},
		Transport: &config.Transport{PlainHTTP: &config.Acknowledgement{Reason: "test"}},
	}
	p, err := Factory(r, envFor(""))
	if err != nil {
		t.Fatal(err)
	}
	if ms, err := p.ListManifests(context.Background(), "app"); err != nil || len(ms) != 1 {
		t.Fatalf("%v %v", ms, err)
	}

	dir := t.TempDir()
	certFile, keyFile := selfSigned(t, dir)
	tlsSrv := httptest.NewUnstartedServer(newFakeRegistryWithImage())
	tlsSrv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS12}
	tlsSrv.StartTLS()
	t.Cleanup(tlsSrv.Close)
	ca := filepath.Join(dir, "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsSrv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	r = &config.Registry{
		Name: "mtls", Endpoint: strings.TrimPrefix(tlsSrv.URL, "https://"),
		AuthRef:   config.AuthRef{AuthType: "client-cert", SecretRefs: map[string]config.SecretRef{"cert": {File: certFile}, "key": {File: keyFile}}},
		Transport: &config.Transport{CAFile: ca},
	}
	p, err = Factory(r, envFor(dir))
	if err != nil {
		t.Fatal(err)
	}
	if ms, err := p.ListManifests(context.Background(), "app"); err != nil || len(ms) != 1 {
		t.Fatalf("mTLS: %v %v", ms, err)
	}
	r.AuthRef = config.AuthRef{AuthType: "anonymous"}
	p, _ = Factory(r, envFor(dir))
	if _, err := p.ListManifests(context.Background(), "app"); err == nil {
		t.Fatal("without a client certificate the handshake must fail")
	}
}

func newFakeRegistryWithImage() *fakeRegistry {
	f := newFakeRegistry()
	f.addImage("app", "", 1, "v1")
	return f
}
