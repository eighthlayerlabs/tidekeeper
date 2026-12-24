//go:build security

package security

import (
	"context"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/digitalocean"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/dockerhub"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/ghcr"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/harbor"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

type deleter interface {
	Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error)
	Untag(ctx context.Context, repo, tag string) (providers.Outcome, error)
}

// TestNeverDeletesByTag: a delete always names a digest. Given a tag (which
// a registry would resolve to the whole manifest) or a malformed digest,
// every adapter refuses before sending anything; an untag never takes a
// path. (The ACR, ECR and GAR modules test the same in their contract
// tests.)
func TestNeverDeletesByTag(t *testing.T) {
	srv := newRecorder(t, nil)
	h := srv.host()
	adapters := map[string]func() (deleter, error){
		"oci": func() (deleter, error) { return oci.New(oci.Options{Endpoint: h, PlainHTTP: true}) },
		"harbor": func() (deleter, error) {
			return harbor.New(harbor.Options{Endpoint: h, PlainHTTP: true, Username: "u", Password: "p"})
		},
		"ghcr": func() (deleter, error) {
			return ghcr.New(ghcr.Options{Endpoint: h, PlainHTTP: true, APIBase: srv.srv.URL, Token: "t", Username: "u"})
		},
		"dockerhub": func() (deleter, error) {
			return dockerhub.New(dockerhub.Options{Registry: h, PlainHTTP: true, HubBase: srv.srv.URL, Identifier: "u", Secret: "s"})
		},
		"digitalocean": func() (deleter, error) {
			return digitalocean.New(digitalocean.Options{Endpoint: h, PlainHTTP: true, APIBase: srv.srv.URL, Token: "t"})
		},
	}
	repo := map[string]string{"oci": "app", "harbor": "proj/app", "ghcr": "org/app", "dockerhub": "org/app", "digitalocean": "reg/app"}
	for name, mk := range adapters {
		a, err := mk()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, ref := range []core.Digest{"latest", "v1.2.3", "sha256:abc", "sha256:" + core.Digest(strings.Repeat("z", 64)), "../latest"} {
			if out, err := a.Delete(t.Context(), repo[name], ref); err == nil {
				t.Errorf("%s: Delete(%q) = %v, want an error", name, ref, out)
			}
		}
		for _, tag := range []string{"../x", "a/b", "", "-x"} {
			if out, err := a.Untag(t.Context(), repo[name], tag); err == nil {
				t.Errorf("%s: Untag(%q) = %v, want an error", name, tag, out)
			}
		}
	}
	for _, m := range srv.methods() {
		if strings.HasPrefix(m, http.MethodDelete) {
			t.Errorf("a DELETE was sent: %s", m)
		}
	}
}

// TestCredentialsNeverFollowRedirects: a server that redirects elsewhere
// never receives the credentials. The REST and Kubernetes clients do not
// follow redirects at all; the registry client follows them (blob
// downloads redirect to storage) but without the Authorization header.
func TestCredentialsNeverFollowRedirects(t *testing.T) {
	elsewhere := newRecorder(t, nil)
	// Another host name for the same loopback server: Go keeps credentials
	// only on a redirect to the same host (or a subdomain).
	other := strings.Replace(elsewhere.srv.URL, "127.0.0.1", "localhost", 1)
	redirect := func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other+r.URL.Path, http.StatusTemporaryRedirect)
	}

	t.Run("registry", func(t *testing.T) {
		reg := newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				w.Header().Set("WWW-Authenticate", `Basic realm="r"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			redirect(w, r)
		})
		a, err := oci.New(oci.Options{Endpoint: reg.host(), PlainHTTP: true, Credential: orasauth.Credential{Username: "u", Password: password}})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = a.ResolveTag(t.Context(), "app", "v1")
		_, _ = a.ListManifests(t.Context(), "app")
	})
	t.Run("rest", func(t *testing.T) {
		api := newRecorder(t, redirect)
		c := &rest.Client{HTTP: rest.NewHTTPClient(nil), Authorize: func(_ context.Context, r *http.Request) error {
			r.Header.Set("Authorization", "Bearer "+password)
			return nil
		}}
		u, _ := url.Parse(api.srv.URL + "/v2/registry")
		resp, err := c.Do(t.Context(), http.MethodGet, u, nil)
		if err == nil {
			_ = resp.Body.Close()
			t.Error("a redirect is not a success")
		}
	})
	t.Run("kubernetes", func(t *testing.T) {
		api := httptest.NewTLSServer(http.HandlerFunc(redirect))
		defer api.Close()
		pool := x509.NewCertPool()
		pool.AddCert(api.Certificate())
		u, _ := url.Parse(api.URL)
		tlsCfg := api.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		tlsCfg.RootCAs = pool
		c := kube.NewClient(kube.Config{Server: u, TLS: tlsCfg, Token: func() (string, error) { return password, nil }}, nil)
		if _, err := c.ServerVersion(t.Context()); err == nil {
			t.Error("a redirect is not a success")
		}
	})
	if len(elsewhere.seen()) == 0 {
		t.Error("control: the registry client follows redirects (blob storage), so the other host is reached")
	}
	for _, r := range elsewhere.seen() {
		if a := r.Header.Get("Authorization"); a != "" {
			t.Errorf("credentials sent to another host: %s %s Authorization=%q", r.Method, r.URL.Path, a)
		}
	}
}

// TestTokenRealmIsNotFollowedToInternalAddresses: a registry whose bearer
// challenge sends the token request (with the credentials) to another
// host on a loopback, link-local or cloud metadata address (SSRF) is
// refused by the default client. (A realm on the registry's own host is
// allowed by design: registries on loopback or inside a cluster.)
func TestTokenRealmIsNotFollowedToInternalAddresses(t *testing.T) {
	realm := newRecorder(t, nil)
	realmURL := strings.Replace(realm.srv.URL, "127.0.0.1", "localhost", 1)
	for _, target := range []string{realmURL + "/token", "http://169.254.169.254/latest/meta-data/token"} {
		reg := newRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+target+`",service="r"`)
			w.WriteHeader(http.StatusUnauthorized)
		})
		a, err := oci.New(oci.Options{Endpoint: reg.host(), PlainHTTP: true, Credential: orasauth.Credential{Username: "u", Password: password}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.ListManifests(t.Context(), "app"); err == nil || !strings.Contains(err.Error(), "blocked prefix") {
			t.Errorf("realm %s: want a blocked-prefix error, got %v", target, err)
		}
	}
	if n := len(realm.seen()); n != 0 {
		t.Errorf("the token realm on loopback was contacted %d times", n)
	}
	// Control: with the denylist lifted (tests only) the same realm is
	// reached, so the refusal above is the denylist, not a broken setup.
	reg := newRecorder(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="`+realmURL+`/token",service="r"`)
		w.WriteHeader(http.StatusUnauthorized)
	})
	open, err := oci.New(oci.Options{Endpoint: reg.host(), PlainHTTP: true, Credential: orasauth.Credential{Username: "u", Password: password}, BlockedRealmPrefixes: []netip.Prefix{}})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = open.ListManifests(t.Context(), "app")
	if len(realm.seen()) == 0 {
		t.Error("control: without the denylist the realm is contacted")
	}
}
