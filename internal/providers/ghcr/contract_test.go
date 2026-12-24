package ghcr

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

	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/ocitest"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/rest"
)

// Contract tests: the adapter against a GitHub REST API fake whose answers
// follow the schemas and examples of docs.github.com/en/rest/packages
// (API version 2026-03-10), and an in-memory ghcr.io. `make test-contract`
// runs every TestContract*. Not validated against the real service.

const token = "ghp_fake"

var (
	amd64 = ocitest.Platform{OS: "linux", Arch: "amd64"}
	arm64 = ocitest.Platform{OS: "linux", Arch: "arm64"}
	t0    = time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
)

// fakeGitHub serves the Packages endpoints of one owner.
type fakeGitHub struct {
	mu       sync.Mutex
	owner    string
	ownerTyp string // Organization or User
	pkg      string // package name (may contain "/")
	versions []map[string]any
	deleted  map[string]bool // version IDs
	scopes   *string         // X-OAuth-Scopes; nil omits the header
	limited  []http.Header   // rate-limit answers to send first
	requests []string
}

func (f *fakeGitHub) addVersion(id int, digest string, created time.Time, tags ...string) {
	if tags == nil {
		tags = []string{}
	}
	f.versions = append(f.versions, map[string]any{
		"id": id, "name": digest,
		"url":              fmt.Sprintf("https://api.github.com/orgs/%s/packages/container/%s/versions/%d", f.owner, f.pkg, id),
		"package_html_url": fmt.Sprintf("https://github.com/orgs/%s/packages/container/package/%s", f.owner, f.pkg),
		"html_url":         fmt.Sprintf("https://github.com/orgs/%s/packages/container/%s/%d", f.owner, f.pkg, id),
		"created_at":       created.Format(time.RFC3339), "updated_at": created.Add(time.Hour).Format(time.RFC3339),
		"metadata": map[string]any{"package_type": "container", "container": map[string]any{"tags": tags}},
	})
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
	if len(f.limited) > 0 {
		for k, v := range f.limited[0] {
			w.Header()[k] = v
		}
		status := http.StatusForbidden
		if w.Header().Get("Retry-After") != "" {
			status = http.StatusTooManyRequests
		}
		f.limited = f.limited[1:]
		writeJSON(w, status, map[string]string{"message": "API rate limit exceeded"})
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-GitHub-Api-Version") != apiVersion {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Bad credentials"})
		return
	}
	if f.scopes != nil {
		w.Header().Set("X-OAuth-Scopes", *f.scopes)
	}
	kind := map[string]string{"Organization": "orgs", "User": "users"}[f.ownerTyp]
	pkgPath := "/" + kind + "/" + f.owner + "/packages/container/" + strings.ReplaceAll(f.pkg, "/", "%2F")
	path := r.URL.EscapedPath()
	switch {
	case path == "/rate_limit":
		writeJSON(w, 200, map[string]any{"resources": map[string]any{}})
	case path == "/users/"+f.owner:
		writeJSON(w, 200, map[string]any{"login": f.owner, "type": f.ownerTyp})
	case path == pkgPath:
		writeJSON(w, 200, map[string]any{"name": f.pkg, "package_type": "container"})
	case path == pkgPath+"/versions" && r.Method == http.MethodGet:
		f.page(w, r)
	case strings.HasPrefix(path, pkgPath+"/versions/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(path, pkgPath+"/versions/")
		if f.deleted[id] {
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
			return
		}
		f.deleted[id] = true
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
	}
}

// page serves versions newest first, per_page at a time, with a Link to
// the next page as GitHub does.
func (f *fakeGitHub) page(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("state") != "active" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": "state"})
		return
	}
	var live []map[string]any
	for _, v := range f.versions {
		if !f.deleted[strconv.Itoa(v["id"].(int))] {
			live = append(live, v)
		}
	}
	per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	lo, hi := min((page-1)*per, len(live)), min(page*per, len(live))
	if hi < len(live) {
		q := r.URL.Query()
		q.Set("page", strconv.Itoa(page+1))
		w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?%s>; rel="next"`, r.Host, r.URL.EscapedPath(), q.Encode()))
	}
	writeJSON(w, 200, live[lo:hi])
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type scenario struct {
	gh                          *fakeGitHub
	a                           *Adapter
	v1, v2, orphan, idx, c1, c2 string
	uidx, u1, u2                string
	slept                       []time.Duration
}

// newScenario: package example-org/tools/cli with two tagged images, an
// untagged image, a tagged index and an untagged index; GHCR lists every
// index child as an untagged version.
func newScenario(t *testing.T, ownerType string) *scenario {
	t.Helper()
	reg := ocitest.New()
	reg.User, reg.Password = "tidekeeper", token
	repo := "example-org/tools/cli"
	s := &scenario{}
	s.v1, _ = reg.Image(repo, "v1", amd64, "v1")
	s.v2, _ = reg.Image(repo, "v2", amd64, "v2", "latest")
	s.orphan, _ = reg.Image(repo, "orphan", amd64)
	c1, n1 := reg.Image(repo, "c1", amd64)
	c2, n2 := reg.Image(repo, "c2", arm64)
	s.c1, s.c2 = c1, c2
	s.idx, _ = reg.Index(repo, []ocitest.Child{{Digest: c1, Size: n1, Platform: amd64}, {Digest: c2, Size: n2, Platform: arm64}}, "multi")
	u1, m1 := reg.Image(repo, "u1", amd64)
	u2, m2 := reg.Image(repo, "u2", arm64)
	s.u1, s.u2 = u1, u2
	s.uidx, _ = reg.Index(repo, []ocitest.Child{{Digest: u1, Size: m1, Platform: amd64}, {Digest: u2, Size: m2, Platform: arm64}})

	s.gh = &fakeGitHub{owner: "example-org", ownerTyp: ownerType, pkg: "tools/cli", deleted: map[string]bool{}}
	for i, v := range []struct {
		d    string
		tags []string
	}{{s.uidx, nil}, {s.u2, nil}, {s.u1, nil}, {s.idx, []string{"multi"}}, {c2, nil}, {c1, nil}, {s.orphan, nil}, {s.v2, []string{"latest", "v2"}}, {s.v1, []string{"v1"}}} {
		s.gh.addVersion(100-i, v.d, t0.Add(-time.Duration(i)*24*time.Hour), v.tags...)
	}
	regSrv, apiSrv := httptest.NewServer(reg), httptest.NewServer(s.gh)
	t.Cleanup(regSrv.Close)
	t.Cleanup(apiSrv.Close)
	a, err := New(Options{
		Endpoint: strings.TrimPrefix(regSrv.URL, "http://"), PlainHTTP: true, APIBase: apiSrv.URL, Token: token, PageSize: 4,
		Sleep: func(d time.Duration) <-chan time.Time {
			s.slept = append(s.slept, d)
			c := make(chan time.Time, 1)
			c <- time.Now()
			return c
		},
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
	for _, typ := range []string{"Organization", "User"} {
		t.Run(typ, func(t *testing.T) {
			s := newScenario(t, typ)
			ms, err := s.a.ListManifests(t.Context(), "example-org/tools/cli")
			if err != nil {
				t.Fatal(err)
			}
			if len(ms) != 9 {
				t.Fatalf("want 9 manifests, got %d", len(ms))
			}
			m := byDigest(ms)
			if !slices.Equal(m[s.v2].TagNames(), []string{"latest", "v2"}) || m[s.v2].Platform != "linux/amd64" {
				t.Errorf("v2: %+v", m[s.v2])
			}
			if want := t0.Add(-7 * 24 * time.Hour); !m[s.v2].Created.Equal(want) || !m[s.v2].Updated.Equal(want.Add(time.Hour)) {
				t.Errorf("dates come from the version: %+v", m[s.v2])
			}
			if !slices.Equal(m[s.idx].Children, []core.Digest{core.Digest(s.c1), core.Digest(s.c2)}) {
				t.Errorf("tagged index children: %v", m[s.idx].Children)
			}
			// The untagged index is walked from its version, so its children
			// are known and protected while it is kept.
			if !slices.Equal(m[s.uidx].Children, []core.Digest{core.Digest(s.u1), core.Digest(s.u2)}) {
				t.Errorf("untagged index children: %v", m[s.uidx].Children)
			}
			if m[s.u2].Platform != "linux/arm64" || len(m[s.orphan].Tags) != 0 {
				t.Errorf("children and orphans: %+v %+v", m[s.u2], m[s.orphan])
			}
			var pages int
			for _, r := range s.gh.requests {
				if strings.Contains(r, "/packages/container/tools%2Fcli/versions?") {
					pages++
				}
			}
			if pages != 3 {
				t.Errorf("want 3 version pages of 4 (Link rel=next), got %d: %v", pages, s.gh.requests)
			}
		})
	}
}

func TestContractDelete(t *testing.T) {
	s := newScenario(t, "Organization")
	repo := "example-org/tools/cli"
	if _, err := s.a.ListManifests(t.Context(), repo); err != nil {
		t.Fatal(err)
	}
	for i, want := range []providers.Outcome{providers.Deleted, providers.NoOp} {
		if got, err := s.a.Delete(t.Context(), repo, core.Digest(s.orphan)); err != nil || got != want {
			t.Errorf("delete #%d: %v %v, want %v", i+1, got, err, want)
		}
	}
	if !slices.Contains(s.gh.requests, "DELETE /orgs/example-org/packages/container/tools%2Fcli/versions/94") {
		t.Errorf("delete goes to the version of the digest: %v", s.gh.requests)
	}
	// Without a previous listing the version is looked up afresh.
	fresh := newScenario(t, "Organization")
	if got, err := fresh.a.Delete(t.Context(), repo, core.Digest(fresh.v1)); err != nil || got != providers.Deleted {
		t.Errorf("delete without listing: %v %v", got, err)
	}
	if got, err := s.a.Delete(t.Context(), repo, core.Digest(ocitest.Digest([]byte("absent")))); err != nil || got != providers.NoOp {
		t.Errorf("unknown digest: %v %v", got, err)
	}
	if _, err := s.a.Delete(t.Context(), "example-org/absent", core.Digest(s.orphan)); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent repository is an error, not a no-op: %v", err)
	}
	if _, err := s.a.Delete(t.Context(), repo, "v1"); err == nil {
		t.Error("a tag must never be deleted as a digest")
	}
	if _, err := s.a.Untag(t.Context(), repo, "v1"); !errors.Is(err, providers.ErrUnsupported) {
		t.Errorf("untag: want ErrUnsupported, got %v", err)
	}
	if _, err := s.a.ListManifests(t.Context(), "example-org/absent"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent package: %v", err)
	}
	if _, err := s.a.ListRepositories(t.Context()); !errors.Is(err, providers.ErrNoCatalog) {
		t.Errorf("catalog: %v", err)
	}
}

func TestContractRateLimits(t *testing.T) {
	s := newScenario(t, "Organization")
	reset := strconv.FormatInt(time.Now().Add(30*time.Second).Unix(), 10)
	s.gh.limited = []http.Header{
		{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {reset}},
		{"Retry-After": {"7"}},
	}
	if _, err := s.a.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(s.slept) != 2 || s.slept[0] < 20*time.Second || s.slept[0] > 32*time.Second || s.slept[1] != 7*time.Second {
		t.Errorf("waits: %v", s.slept)
	}
	s.gh.limited = []http.Header{{"Retry-After": {"1"}}, {"Retry-After": {"1"}}, {"Retry-After": {"1"}}, {"Retry-After": {"1"}}}
	if _, err := s.a.Ping(t.Context()); !errors.Is(err, rest.ErrRateLimited) {
		t.Errorf("want ErrRateLimited after %d retries, got %v", rest.MaxRetries, err)
	}
	s.gh.limited = []http.Header{{"Retry-After": {"3600"}}}
	if _, err := s.a.Ping(t.Context()); !errors.Is(err, rest.ErrRateLimited) {
		t.Errorf("a wait longer than %s is not taken: %v", rest.MaxWait, err)
	}
}

func TestContractPreflightProbes(t *testing.T) {
	s := newScenario(t, "Organization")
	for _, c := range []struct {
		scopes *string
		want   providers.Permission
	}{
		{ptr("read:packages, delete:packages"), providers.PermissionUnverifiable},
		{ptr("read:packages, write:packages"), providers.PermissionDenied},
		{nil, providers.PermissionUnverifiable},
	} {
		s.gh.scopes = c.scopes
		got, detail, err := s.a.DeletePermission(t.Context(), "example-org/tools/cli")
		if err != nil || got != c.want || detail == "" {
			t.Errorf("scopes %v: %v %q %v", c.scopes, got, detail, err)
		}
	}
	if ok, err := s.a.RepositoryExists(t.Context(), "example-org/tools/cli"); err != nil || !ok {
		t.Errorf("exists: %v %v", ok, err)
	}
	if ok, err := s.a.RepositoryExists(t.Context(), "example-org/nope"); err != nil || ok {
		t.Errorf("absent: %v %v", ok, err)
	}
	if ok, err := s.a.RepositoryExists(t.Context(), "nobody/x"); err != nil || ok {
		t.Errorf("unknown owner: %v %v", ok, err)
	}
	d, err := s.a.ResolveTag(t.Context(), "example-org/tools/cli", "v1")
	if err != nil || string(d) != s.v1 {
		t.Errorf("resolve through ghcr.io with the token as password: %v %v", d, err)
	}
	bad, _ := New(Options{Endpoint: "ghcr.invalid", APIBase: s.a.apiBase, Token: "wrong"})
	if _, err := bad.Ping(t.Context()); !errors.Is(err, providers.ErrDenied) {
		t.Errorf("bad token: %v", err)
	}
}

func TestContractVersionNameNotDigest(t *testing.T) {
	s := newScenario(t, "Organization")
	s.gh.versions[0]["name"] = "not-a-digest"
	if _, err := s.a.ListManifests(t.Context(), "example-org/tools/cli"); err == nil || !strings.Contains(err.Error(), "not a digest") {
		t.Errorf("fail closed: %v", err)
	}
}

func ptr(s string) *string { return &s }

// FuzzRecords: a package version is a digest or the listing fails.
func FuzzRecords(f *testing.F) {
	f.Add([]byte(`[{"id":1,"name":"sha256:` + strings.Repeat("a", 64) + `","created_at":"2026-12-01T00:00:00Z","metadata":{"container":{"tags":["v1","latest"]}}}]`))
	f.Add([]byte(`[{"id":2,"name":"latest"}]`))
	f.Add([]byte(`[{"id":3,"name":"sha256:abc","created_at":"0001-01-01T00:00:00Z"}]`))
	f.Fuzz(func(t *testing.T, b []byte) {
		var vs []version
		if json.Unmarshal(b, &vs) != nil {
			return
		}
		recs, err := records(vs)
		if err != nil {
			return
		}
		for _, r := range recs {
			if godigest.Digest(r.Digest).Validate() != nil {
				t.Fatalf("accepted version %q", r.Digest)
			}
		}
	})
}
