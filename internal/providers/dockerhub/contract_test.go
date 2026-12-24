package dockerhub

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/ocitest"
)

// Contract tests: the adapter against a Hub API fake shaped after Docker's
// published OpenAPI (hub.docker.com/v2/namespaces, consulted 2026-12-17)
// and an in-memory registry. Not validated against the real service.

const (
	org, secret = "example", "dckr_oat_fake"
	repo        = "example/web"
)

var (
	amd64 = ocitest.Platform{OS: "linux", Arch: "amd64"}
	arm64 = ocitest.Platform{OS: "linux", Arch: "arm64"}
	t0    = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
)

type hubTag struct {
	name           string
	pushed, pulled time.Time
	images         []map[string]any
}

type fakeHub struct {
	mu          sync.Mutex
	tags        []hubTag
	write       bool
	exchanges   int
	tagRequests int
}

func img(digest string, p ocitest.Platform, size int, pushed, pulled time.Time) map[string]any {
	return map[string]any{
		"architecture": p.Arch, "os": p.OS, "variant": nil, "digest": digest, "size": size, "status": "active",
		"last_pulled": pulled.Format(time.RFC3339), "last_pushed": pushed.Format(time.RFC3339),
	}
}

func (f *fakeHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/v2/auth/token" && r.Method == http.MethodPost {
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["identifier"] != org || in["secret"] != secret {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "incorrect credentials"})
			return
		}
		f.exchanges++
		writeJSON(w, 200, map[string]string{"access_token": fmt.Sprintf("jwt-%d", f.exchanges)})
		return
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer jwt-") {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "unauthorized"})
		return
	}
	switch r.URL.Path {
	case "/v2/namespaces/example/repositories/web":
		writeJSON(w, 200, map[string]any{
			"name": "web", "namespace": "example", "is_private": true,
			"permissions":             map[string]bool{"read": true, "write": f.write, "admin": false},
			"immutable_tags_settings": map[string]any{"enabled": true, "rules": []string{"^release-.*$"}},
		})
	case "/v2/namespaces/example/repositories/web/tags":
		f.tagRequests++
		f.tagsPage(w, r)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "object not found"})
	}
}

func (f *fakeHub) tagsPage(w http.ResponseWriter, r *http.Request) {
	size, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	lo, hi := min((page-1)*size, len(f.tags)), min(page*size, len(f.tags))
	var results []map[string]any
	for _, t := range f.tags[lo:hi] {
		results = append(results, map[string]any{
			"id": 1, "name": t.name, "full_size": 1000, "last_updated": t.pushed.Format(time.RFC3339),
			"tag_last_pulled": t.pulled.Format(time.RFC3339), "tag_last_pushed": t.pushed.Format(time.RFC3339),
			"tag_status": "active", "v2": true, "images": t.images,
		})
	}
	var next any
	if hi < len(f.tags) {
		next = fmt.Sprintf("http://%s%s?page=%d&page_size=%d", r.Host, r.URL.Path, page+1, size)
	}
	writeJSON(w, 200, map[string]any{"count": len(f.tags), "next": next, "previous": nil, "results": results})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type scenario struct {
	hub                 *fakeHub
	reg                 *ocitest.Registry
	a                   *Adapter
	now                 time.Time
	v1, v2, idx, c1, c2 string
	rel, orphan         string
}

func newScenario(t *testing.T) *scenario {
	t.Helper()
	s := &scenario{reg: ocitest.New(), hub: &fakeHub{write: true}, now: t0}
	s.reg.User, s.reg.Password, s.reg.RefuseReferenced = org, secret, true
	var n1, n2 int
	s.v1, _ = s.reg.Image(repo, "v1", amd64, "v1")
	s.v2, _ = s.reg.Image(repo, "v2", amd64, "v2", "latest")
	s.c1, n1 = s.reg.Image(repo, "c1", amd64)
	s.c2, n2 = s.reg.Image(repo, "c2", arm64)
	s.idx, _ = s.reg.Index(repo, []ocitest.Child{{Digest: s.c1, Size: n1, Platform: amd64}, {Digest: s.c2, Size: n2, Platform: arm64}}, "multi")
	s.rel, _ = s.reg.Image(repo, "rel", amd64, "release-1")
	s.orphan, _ = s.reg.Image(repo, "orphan", amd64)
	day := 24 * time.Hour
	s.hub.tags = []hubTag{
		{"latest", t0.Add(-5 * day), t0.Add(-1 * day), []map[string]any{img(s.v2, amd64, 300, t0.Add(-6*day), t0.Add(-1*day))}},
		{"multi", t0.Add(-9 * day), t0.Add(-3 * day), []map[string]any{
			img(s.c1, amd64, 400, t0.Add(-9*day), t0.Add(-3*day)), img(s.c2, arm64, 500, t0.Add(-9*day), time.Time{}),
		}},
		{"release-1", t0.Add(-40 * day), t0.Add(-40 * day), []map[string]any{img(s.rel, amd64, 100, t0.Add(-40*day), t0.Add(-40*day))}},
		{"v1", t0.Add(-30 * day), t0.Add(-2 * day), []map[string]any{img(s.v1, amd64, 200, t0.Add(-30*day), t0.Add(-2*day))}},
		{"v2", t0.Add(-6 * day), t0.Add(-4 * day), []map[string]any{img(s.v2, amd64, 300, t0.Add(-6*day), t0.Add(-1*day))}},
	}
	regSrv, hubSrv := httptest.NewServer(s.reg), httptest.NewServer(s.hub)
	t.Cleanup(regSrv.Close)
	t.Cleanup(hubSrv.Close)
	a, err := New(Options{
		Registry: strings.TrimPrefix(regSrv.URL, "http://"), PlainHTTP: true, HubBase: hubSrv.URL,
		Identifier: org, Secret: secret, PageSize: 2, Now: func() time.Time { return s.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	s.a = a
	return s
}

func byDigest(ms []core.Manifest) map[string]core.Manifest {
	out := map[string]core.Manifest{}
	for _, m := range ms {
		out[string(m.Digest)] = m
	}
	return out
}

func TestContractListManifests(t *testing.T) {
	s := newScenario(t)
	ms, err := s.a.ListManifests(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 6 {
		t.Fatalf("want 4 tagged manifests and 2 index children (the orphan is invisible), got %d", len(ms))
	}
	if len(s.reg.ManifestGets) != 0 {
		t.Errorf("listing must use HEAD only (a GET is a pull on Docker Hub): %v", s.reg.ManifestGets)
	}
	if s.hub.tagRequests != 3 {
		t.Errorf("want 3 tag pages of 2 following next, got %d", s.hub.tagRequests)
	}
	m := byDigest(ms)
	v2 := m[s.v2]
	if !slices.Equal(v2.TagNames(), []string{"latest", "v2"}) || v2.Platform != "linux/amd64" || v2.SizeBytes != 300 {
		t.Errorf("v2: %+v", v2)
	}
	day := 24 * time.Hour
	if !v2.Created.Equal(t0.Add(-6*day)) || !v2.Updated.Equal(t0.Add(-5*day)) || v2.LastPulled == nil || !v2.LastPulled.Equal(t0.Add(-1*day)) {
		t.Errorf("v2 dates: created %s updated %s pulled %v", v2.Created, v2.Updated, v2.LastPulled)
	}
	ix := m[s.idx]
	if !slices.Equal(ix.Children, []core.Digest{core.Digest(s.c1), core.Digest(s.c2)}) || !ix.SizeIsBound || ix.SizeBytes != 900 {
		t.Errorf("index: %+v", ix)
	}
	if c := m[s.c2]; c.Platform != "linux/arm64" || c.LastPulled != nil || len(c.Tags) != 0 {
		t.Errorf("child never pulled: %+v", c)
	}
	if !m[s.rel].Immutable || m[s.v1].Immutable {
		t.Errorf("immutability rules: release-1 %v, v1 %v", m[s.rel].Immutable, m[s.v1].Immutable)
	}
}

func TestContractHubToken(t *testing.T) {
	s := newScenario(t)
	for range 2 {
		if _, err := s.a.RepositoryExists(t.Context(), repo); err != nil {
			t.Fatal(err)
		}
	}
	if s.hub.exchanges != 1 {
		t.Errorf("the Hub JWT is reused: %d exchanges", s.hub.exchanges)
	}
	s.now = s.now.Add(10 * time.Minute)
	if _, err := s.a.RepositoryExists(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	if s.hub.exchanges != 2 {
		t.Errorf("the Hub JWT is renewed before its 10 minutes: %d exchanges", s.hub.exchanges)
	}
	bad, _ := New(Options{HubBase: s.a.hubBase, Identifier: org, Secret: "wrong"})
	if _, err := bad.Ping(t.Context()); !errors.Is(err, providers.ErrDenied) || !strings.Contains(err.Error(), "incorrect credentials") {
		t.Errorf("bad secret: %v", err)
	}
}

func TestContractDelete(t *testing.T) {
	s := newScenario(t)
	if got, err := s.a.Delete(t.Context(), repo, core.Digest(s.orphan)); err != nil || got != providers.Deleted {
		t.Errorf("untagged: %v %v", got, err)
	}
	if got, err := s.a.Delete(t.Context(), repo, core.Digest(s.orphan)); err != nil || got != providers.NoOp {
		t.Errorf("again: %v %v", got, err)
	}
	_, err := s.a.Delete(t.Context(), repo, core.Digest(s.v1))
	if !errors.Is(err, providers.ErrDenied) || !strings.Contains(err.Error(), "still referenced") {
		t.Errorf("tagged: want Hub's refusal explained, got %v", err)
	}
	s.reg.RefuseReferenced, s.reg.AsyncDelete = false, true
	// The registry client retries the DELETE after the 500 and gets 404:
	// the outcome is deleted or noop, never an error, and the manifest is gone.
	if got, err := s.a.Delete(t.Context(), repo, core.Digest(s.v1)); err != nil || (got != providers.Deleted && got != providers.NoOp) {
		t.Errorf("500 while deleting in the background, then gone: %v %v", got, err)
	}
	if !slices.Contains(s.reg.Deleted, s.v1) {
		t.Errorf("v1 not deleted: %v", s.reg.Deleted)
	}
	if _, err := s.a.Delete(t.Context(), "example/absent", core.Digest(s.orphan)); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent repository is an error, not a no-op: %v", err)
	}
	if _, err := s.a.Delete(t.Context(), repo, "v2"); err == nil {
		t.Error("a tag is never a digest")
	}
	if _, err := s.a.Untag(t.Context(), repo, "v2"); !errors.Is(err, providers.ErrUnsupported) {
		t.Errorf("untag: %v", err)
	}
}

func TestContractPreflightProbes(t *testing.T) {
	s := newScenario(t)
	if p, _, err := s.a.DeletePermission(t.Context(), repo); err != nil || p != providers.PermissionUnverifiable {
		t.Errorf("write: %v %v", p, err)
	}
	s.hub.write = false
	if p, _, err := s.a.DeletePermission(t.Context(), repo); err != nil || p != providers.PermissionDenied {
		t.Errorf("read only: %v %v", p, err)
	}
	if ok, err := s.a.RepositoryExists(t.Context(), "example/absent"); err != nil || ok {
		t.Errorf("absent: %v %v", ok, err)
	}
	if _, err := s.a.ListManifests(t.Context(), "example/absent"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent listing: %v", err)
	}
	if _, err := s.a.ListRepositories(t.Context()); !errors.Is(err, providers.ErrNoCatalog) {
		t.Errorf("catalog: %v", err)
	}
	if d, err := s.a.ResolveTag(t.Context(), repo, "v1"); err != nil || string(d) != s.v1 {
		t.Errorf("resolve: %v %v", d, err)
	}
	if _, err := s.a.ListManifests(t.Context(), "example/a/b"); err == nil {
		t.Error("nested names are not Docker Hub repositories")
	}
}

func TestFactory(t *testing.T) {
	env := providers.Env{Secrets: auth.NewResolver(func(k string) (string, bool) { return "s", k == "SECRET" }, "")}
	ok := []config.AuthRef{
		{AuthType: "static-token", Params: map[string]string{"organization": "example"}, SecretRefs: map[string]config.SecretRef{"token": {Env: "SECRET"}}},
		{AuthType: "static-token", Params: map[string]string{"username": "someone"}, SecretRefs: map[string]config.SecretRef{"token": {Env: "SECRET"}}},
		{AuthType: "basic", Params: map[string]string{"username": "someone"}, SecretRefs: map[string]config.SecretRef{"password": {Env: "SECRET"}}},
	}
	for _, a := range ok {
		p, err := Factory(&config.Registry{Name: "hub", Endpoint: "docker.io", AuthRef: a}, env)
		if err != nil {
			t.Errorf("%+v: %v", a, err)
			continue
		}
		if p.(*Adapter).id == "" || p.(*Adapter).Endpoint().Host != registryHost {
			t.Errorf("%+v: %+v", a, p)
		}
	}
	if _, err := Factory(&config.Registry{Name: "hub", AuthRef: config.AuthRef{AuthType: "static-token", SecretRefs: map[string]config.SecretRef{"token": {Env: "SECRET"}}}}, env); err == nil {
		t.Error("a token without organization or username must fail")
	}
}

// TestContractReferrers (ADR 0048): signatures come from the referrers API,
// without a manifest GET; without the API, listing goes on and the API is
// not asked for again.
func TestContractReferrers(t *testing.T) {
	s := newScenario(t)
	s.reg.ReferrersAPI = true
	sig, _ := s.reg.Referrer(repo, s.v1, "application/vnd.dev.cosign.artifact.sig.v1+json", "sig", map[string]string{"org.opencontainers.image.created": "2026-12-01T00:00:00Z"})
	ms, err := s.a.ListManifests(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if m := byDigest(ms)[sig]; m.Subject != core.Digest(s.v1) || m.Created.IsZero() {
		t.Errorf("signature: %+v", m)
	}
	if len(s.reg.ManifestGets) != 0 {
		t.Errorf("no manifest GET (a pull on Docker Hub): %v", s.reg.ManifestGets)
	}

	s = newScenario(t) // ReferrersAPI off
	for range 2 {
		if ms, err := s.a.ListManifests(t.Context(), repo); err != nil || len(ms) != 6 {
			t.Fatalf("listing without the referrers API: %d %v", len(ms), err)
		}
	}
	if len(s.reg.ManifestGets) != 0 {
		t.Errorf("no tag-schema fallback (a GET): %v", s.reg.ManifestGets)
	}
	if len(s.reg.ReferrersGets) != 1 {
		t.Errorf("an API Hub lacks is asked for once: %v", s.reg.ReferrersGets)
	}
}
