package kube

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

// fakeAPI is a minimal API server: /version and SelfSubjectAccessReview
// answering from allowed ("verb group/resource").
type fakeAPI struct {
	token   string
	allowed map[string]bool
}

func (f fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"kind":"Status","message":"Unauthorized"}`))
		return
	}
	switch r.URL.Path {
	case "/version":
		_, _ = w.Write([]byte(`{"gitVersion":"v1.35.0"}`))
	case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		var rev struct {
			Spec struct {
				ResourceAttributes Access `json:"resourceAttributes"`
			} `json:"spec"`
		}
		_ = json.NewDecoder(r.Body).Decode(&rev)
		a := rev.Spec.ResourceAttributes
		ok := f.allowed[a.Verb+" "+a.Group+"/"+a.Resource]
		_ = json.NewEncoder(w).Encode(map[string]any{"status": map[string]any{"allowed": ok, "reason": "rbac"}})
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"kind":"Status","message":"not found"}`))
	}
}

// apiServer starts a TLS fake and writes its CA to dir/ca.pem.
func apiServer(t *testing.T, dir string, f fakeAPI) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(f)
	t.Cleanup(srv.Close)
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(dir, "ca.pem"), ca, 0o600); err != nil {
		t.Fatal(err)
	}
	return srv
}

func env(dir string, vars map[string]string) Env {
	lookup := func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
	return Env{Secrets: auth.NewResolver(lookup, dir), LookupEnv: lookup}
}

func TestTokenClusterVersionAndCanI(t *testing.T) {
	dir := t.TempDir()
	srv := apiServer(t, dir, fakeAPI{token: "good", allowed: map[string]bool{"list /pods": true}})
	cl := config.Cluster{Name: "prod", Endpoint: srv.URL, CAFile: "ca.pem", Auth: config.AuthRef{AuthType: "token", SecretRefs: map[string]config.SecretRef{"token": {Env: "TOK"}}}}
	cfg, err := ConfigFor(cl, env(dir, map[string]string{"TOK": "good"}))
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(cfg, nil)
	ctx := context.Background()
	v, err := c.ServerVersion(ctx)
	if err != nil || v.GitVersion != "v1.35.0" || v.Date.IsZero() {
		t.Fatalf("%+v %v", v, err)
	}
	if ok, reason, err := c.CanI(ctx, Access{Verb: "list", Resource: "pods"}); !ok || reason != "rbac" || err != nil {
		t.Fatalf("pods: %v %s %v", ok, reason, err)
	}
	if ok, _, _ := c.CanI(ctx, Access{Verb: "list", Group: "apps", Resource: "deployments"}); ok {
		t.Fatal("deployments must be denied")
	}
	if host, _ := c.Endpoint(); !strings.HasPrefix(host, "127.0.0.1:") {
		t.Fatalf("endpoint %s", host)
	}

	bad, _ := ConfigFor(cl, env(dir, map[string]string{"TOK": "bad"}))
	if _, err := NewClient(bad, nil).ServerVersion(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("bad token: %v", err)
	}
	noCA := cl
	noCA.CAFile = ""
	cfg, _ = ConfigFor(noCA, env(dir, map[string]string{"TOK": "good"}))
	if _, err := NewClient(cfg, nil).ServerVersion(ctx); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("untrusted API server certificate must fail: %v", err)
	}
}

func TestInCluster(t *testing.T) {
	dir := t.TempDir()
	srv := apiServer(t, dir, fakeAPI{token: "sa-token"})
	tokenPath := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenPath, []byte("sa-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	host, port, _ := strings.Cut(strings.TrimPrefix(srv.URL, "https://"), ":")
	e := env(dir, map[string]string{envSvcHost: host, envSvcPort: port})
	e.SATokenPath, e.SACAPath = tokenPath, filepath.Join(dir, "ca.pem")
	cfg, err := ConfigFor(config.Cluster{Name: "self", InCluster: true}, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewClient(cfg, nil).ServerVersion(context.Background()); err != nil {
		t.Fatal(err)
	}
	// A rotated token is picked up on the next request.
	_ = os.WriteFile(tokenPath, []byte("rotated"), 0o600)
	if _, err := NewClient(cfg, nil).ServerVersion(context.Background()); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("token must be re-read: %v", err)
	}
	if _, err := ConfigFor(config.Cluster{Name: "self", InCluster: true}, env(dir, nil)); err == nil {
		t.Fatal("outside a pod inCluster must fail")
	}
	if _, err := ConfigFor(config.Cluster{Name: "x", InCluster: true}, Env{LookupEnv: e.LookupEnv, SATokenPath: tokenPath, SACAPath: filepath.Join(dir, "missing")}); err == nil {
		t.Fatal("missing CA must fail")
	}
}

func kubeconfigYAML(server, ca string, user string) string {
	return `apiVersion: v1
kind: Config
current-context: kind
contexts: [{name: kind, context: {cluster: c, user: u}}]
clusters: [{name: c, cluster: {server: "` + server + `", certificate-authority-data: ` + ca + `}}]
users: [{name: u, user: ` + user + `}]
`
}

func TestKubeconfig(t *testing.T) {
	dir := t.TempDir()
	srv := apiServer(t, dir, fakeAPI{token: "kc-token"})
	caPEM, _ := os.ReadFile(filepath.Join(dir, "ca.pem"))
	ca := base64.StdEncoding.EncodeToString(caPEM)
	cluster := func(kc string) (Config, error) {
		cl := config.Cluster{Name: "kind", Endpoint: srv.URL, Auth: config.AuthRef{AuthType: "kubeconfig", SecretRefs: map[string]config.SecretRef{"kubeconfig": {Env: "KC"}}}}
		return ConfigFor(cl, env(dir, map[string]string{"KC": kc}))
	}
	cfg, err := cluster(kubeconfigYAML(srv.URL, ca, "{token: kc-token}"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewClient(cfg, nil).ServerVersion(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, kc := range map[string]string{
		"exec plugin":     kubeconfigYAML(srv.URL, ca, "{exec: {command: kubelogin}}"),
		"server mismatch": kubeconfigYAML("https://10.0.0.1:6443", ca, "{token: t}"),
		"no credentials":  kubeconfigYAML(srv.URL, ca, "{}"),
		"bad ca":          kubeconfigYAML(srv.URL, "!!", "{token: t}"),
		"bad client cert": kubeconfigYAML(srv.URL, ca, "{client-certificate-data: AA==, client-key-data: AA==}"),
		"missing context": strings.Replace(kubeconfigYAML(srv.URL, ca, "{token: t}"), "current-context: kind", "current-context: other", 1),
		"insecure":        strings.Replace(kubeconfigYAML(srv.URL, ca, "{token: t}"), "server:", "insecure-skip-tls-verify: true, server:", 1),
		"invalid yaml":    ":\n- [",
	} {
		if _, err := cluster(kc); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
	if _, err := cluster(kubeconfigYAML(srv.URL, ca, "{exec: {command: x}}")); !errors.Is(err, ErrUnsupportedAuth) {
		t.Fatalf("exec: %v", err)
	}
}

func TestUnsupportedAndInvalid(t *testing.T) {
	for _, cl := range []config.Cluster{
		{Name: "a", Endpoint: "https://k8s.example.com", Auth: config.AuthRef{AuthType: "workload-identity"}},
		{Name: "b", Endpoint: "https://k8s.example.com", Auth: config.AuthRef{AuthType: "magic"}},
		{Name: "c", Endpoint: "http://k8s.example.com", Auth: config.AuthRef{AuthType: "token"}},
		{Name: "d", Endpoint: "https://k8s.example.com", Auth: config.AuthRef{AuthType: "token"}},
		{Name: "e", Endpoint: "https://k8s.example.com", Auth: config.AuthRef{AuthType: "client-cert"}},
	} {
		if _, err := ConfigFor(cl, env(t.TempDir(), nil)); err == nil {
			t.Errorf("%s must fail", cl.Name)
		}
	}
}

// FuzzKubeconfig: a kubeconfig is read from a secret: whatever it holds,
// parsing never panics, never disables TLS verification, and a server
// other than the allowlisted endpoint is refused.
func FuzzKubeconfig(f *testing.F) {
	const endpoint = "https://k8s.example.com:6443"
	ca := base64.StdEncoding.EncodeToString([]byte("not a certificate"))
	for _, user := range []string{"{token: t}", "{}", "{exec: {command: x}}", "{client-certificate-data: AA==, client-key-data: AA==}"} {
		f.Add(kubeconfigYAML(endpoint, ca, user))
	}
	f.Add(strings.Replace(kubeconfigYAML(endpoint, ca, "{token: t}"), "server:", "insecure-skip-tls-verify: true, server:", 1))
	f.Add(kubeconfigYAML("https://10.0.0.1:6443", ca, "{token: t}"))
	f.Add(":\n- [")
	f.Fuzz(func(t *testing.T, kc string) {
		cl := config.Cluster{Name: "c", Endpoint: endpoint, Auth: config.AuthRef{AuthType: "kubeconfig", SecretRefs: map[string]config.SecretRef{"kubeconfig": {Env: "KC"}}}}
		cfg, err := ConfigFor(cl, env(t.TempDir(), map[string]string{"KC": kc}))
		if err != nil {
			return
		}
		if cfg.TLS != nil && cfg.TLS.InsecureSkipVerify {
			t.Fatalf("TLS verification disabled by:\n%s", kc)
		}
		if cfg.Server == nil || "https://"+cfg.Server.Host != endpoint {
			t.Fatalf("server %v is not the allowlisted endpoint:\n%s", cfg.Server, kc)
		}
	})
}
