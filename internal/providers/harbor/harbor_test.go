package harbor

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

func env(vars map[string]string) providers.Env {
	return providers.Env{Secrets: auth.NewResolver(func(k string) (string, bool) { v, ok := vars[k]; return v, ok }, "")}
}

func TestFactory(t *testing.T) {
	_, srv := newFake(t)
	robotAuth := config.AuthRef{AuthType: "robot-account", Params: map[string]string{"username": user}, SecretRefs: map[string]config.SecretRef{"password": {Env: "PW"}}}
	r := &config.Registry{
		Name: "main", Endpoint: strings.TrimPrefix(srv.URL, "http://"), AuthRef: robotAuth,
		Transport: &config.Transport{PlainHTTP: &config.Acknowledgement{Reason: "test"}},
	}
	p, err := Factory(r, env(map[string]string{"PW": pass}))
	if err != nil {
		t.Fatal(err)
	}
	repos, err := p.ListRepositories(t.Context())
	if err != nil || !slices.Equal(repos, []string{"demo/api", "demo/web"}) {
		t.Fatalf("factory-built adapter: %v %v", repos, err)
	}
	if ep := p.(*Adapter).Endpoint(); !ep.PlainHTTP || ep.Host != r.Endpoint {
		t.Errorf("endpoint: %+v", ep)
	}

	if _, err := Factory(r, env(nil)); err == nil {
		t.Error("missing password must fail")
	}
	tls := *r
	tls.Transport = &config.Transport{CAFile: "/nonexistent/ca.pem"}
	if _, err := Factory(&tls, env(map[string]string{"PW": pass})); err == nil {
		t.Error("unreadable caFile must fail")
	}
}

// TestNoCredentialsOnRedirect: basic credentials are never replayed to
// wherever a redirect points.
func TestNoCredentialsOnRedirect(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the redirect target was contacted")
	}))
	defer elsewhere.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusFound)
	}))
	defer srv.Close()
	a := fakeAdapter(t, srv, user)
	if _, err := a.ListRepositories(t.Context()); err == nil || !strings.Contains(err.Error(), "302") {
		t.Errorf("want the redirect reported as an error, got %v", err)
	}
}

func TestKnown(t *testing.T) {
	never := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC) // Harbor's "never pulled"
	for _, in := range []time.Time{{}, never, time.Unix(0, 0)} {
		if !known(in).IsZero() {
			t.Errorf("%s must be unknown", in)
		}
	}
	if at := time.Date(2026, 12, 23, 22, 40, 0, 0, time.FixedZone("x", 3600)); !known(at).Equal(at) || known(at).Location() != time.UTC {
		t.Errorf("known dates are kept, in UTC: %s", known(at))
	}
}

func TestSplitRepository(t *testing.T) {
	for in, want := range map[string][2]string{"team-a/web": {"team-a", "web"}, "team-a/web/frontend": {"team-a", "web/frontend"}} {
		p, n, err := splitRepository(in)
		if err != nil || p != want[0] || n != want[1] {
			t.Errorf("%s: %s %s %v", in, p, n, err)
		}
	}
	for _, bad := range []string{"web", "/web", "team-a/"} {
		if _, _, err := splitRepository(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
