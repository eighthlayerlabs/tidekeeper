package digitalocean

import (
	"encoding/base64"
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

// Contract tests: the adapter against a DigitalOcean API fake shaped after
// docs.digitalocean.com/reference/api/reference/container-registries
// (consulted 2026-12-17) and an in-memory registry.digitalocean.com. Not
// validated against the real service.

const (
	token = "dop_v1_fake"
	repo  = "my-registry/team/app"
)

var (
	amd64 = ocitest.Platform{OS: "linux", Arch: "amd64"}
	arm64 = ocitest.Platform{OS: "linux", Arch: "arm64"}
	t0    = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
)

type fakeDO struct {
	t         *testing.T
	mu        sync.Mutex
	manifests []map[string]any
	deletes   []string
	gone      map[string]bool
	denied    bool
}

func (f *fakeDO) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+token {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"id": "unauthorized", "message": "Unable to authenticate you."})
		return
	}
	if f.denied {
		writeJSON(w, http.StatusForbidden, map[string]string{"id": "forbidden", "message": "You do not have access for the attempted action."})
		return
	}
	base := "/v2/registries/my-registry/repositories/team%2Fapp"
	path := r.URL.EscapedPath()
	switch {
	case r.Method == http.MethodDelete && strings.HasPrefix(path, base+"/"):
		f.delete(w, path, base)
	case r.Method == http.MethodDelete && strings.HasPrefix(path, "/v2/registries/my-registry/repositories/team%2Fabsent/"):
		writeJSON(w, http.StatusNotFound, map[string]string{"id": "not_found", "message": "not found"})
	case r.Method == http.MethodDelete:
		f.delete(w, path, base) // reports the route outside the allow-list
	case path == "/v2/registries":
		writeJSON(w, 200, map[string]any{"registries": []any{map[string]string{"name": "my-registry"}}, "links": map[string]any{}, "meta": map[string]int{"total": 1}})
	case path == "/v2/registries/my-registry/repositoriesV2":
		f.page(w, r, "repositories", []map[string]any{{"name": "team/app", "tag_count": 3}, {"name": "web", "tag_count": 1}})
	case path == base+"/digests":
		f.page(w, r, "manifests", f.live())
	case path == base+"/tags":
		writeJSON(w, 200, map[string]any{"tags": []any{}, "links": map[string]any{}, "meta": map[string]int{"total": 0}})
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"id": "not_found", "message": "The resource you were accessing could not be found."})
	}
}

func (f *fakeDO) live() []map[string]any {
	var out []map[string]any
	for _, m := range f.manifests {
		if !f.gone[m["digest"].(string)] {
			out = append(out, m)
		}
	}
	return out
}

// delete accepts only the two documented DELETE routes.
func (f *fakeDO) delete(w http.ResponseWriter, path, base string) {
	f.deletes = append(f.deletes, path)
	switch {
	case strings.HasPrefix(path, base+"/digests/"), strings.HasPrefix(path, base+"/tags/"):
	default:
		f.t.Errorf("DELETE outside the allow-list: %s", path)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	key := strings.TrimPrefix(strings.TrimPrefix(path, base+"/digests/"), base+"/tags/")
	if f.gone[key] {
		writeJSON(w, http.StatusNotFound, map[string]string{"id": "not_found", "message": "not found"})
		return
	}
	f.gone[key] = true
	w.WriteHeader(http.StatusNoContent)
}

// page serves per_page items with links.pages.next, as DigitalOcean does.
func (f *fakeDO) page(w http.ResponseWriter, r *http.Request, key string, items []map[string]any) {
	per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	lo, hi := min((page-1)*per, len(items)), min(page*per, len(items))
	links := map[string]any{}
	if hi < len(items) {
		links["pages"] = map[string]string{"next": fmt.Sprintf("http://%s%s?page=%d&per_page=%d", r.Host, r.URL.EscapedPath(), page+1, per)}
	}
	writeJSON(w, 200, map[string]any{key: items[lo:hi], "links": links, "meta": map[string]int{"total": len(items)}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type scenario struct {
	do                      *fakeDO
	a                       *Adapter
	v1, idx, c1, c2, orphan string
}

func newScenario(t *testing.T) *scenario {
	t.Helper()
	reg := ocitest.New()
	reg.User, reg.Password = token, token
	s := &scenario{do: &fakeDO{t: t, gone: map[string]bool{}}}
	var n1, n2 int
	s.v1, _ = reg.Image(repo, "v1", amd64, "v1", "latest")
	s.c1, n1 = reg.Image(repo, "c1", amd64)
	s.c2, n2 = reg.Image(repo, "c2", arm64)
	s.idx, _ = reg.Index(repo, []ocitest.Child{{Digest: s.c1, Size: n1, Platform: amd64}, {Digest: s.c2, Size: n2, Platform: arm64}}, "multi")
	s.orphan, _ = reg.Image(repo, "orphan", amd64)
	for i, m := range []struct {
		d    string
		tags []string
	}{{s.v1, []string{"latest", "v1"}}, {s.idx, []string{"multi"}}, {s.c1, nil}, {s.c2, nil}, {s.orphan, nil}} {
		if m.tags == nil {
			m.tags = []string{}
		}
		s.do.manifests = append(s.do.manifests, map[string]any{
			"registry_name": "my-registry", "repository": "team/app", "digest": m.d, "tags": m.tags,
			"compressed_size_bytes": 1000 + i, "size_bytes": 2000 + i,
			"updated_at": t0.Add(-time.Duration(i) * 24 * time.Hour).Format(time.RFC3339), "blobs": []any{},
		})
	}
	regSrv, apiSrv := httptest.NewServer(reg), httptest.NewServer(s.do)
	t.Cleanup(regSrv.Close)
	t.Cleanup(apiSrv.Close)
	a, err := New(Options{Endpoint: strings.TrimPrefix(regSrv.URL, "http://"), PlainHTTP: true, APIBase: apiSrv.URL, Token: token, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	s.a = a
	return s
}

func TestContractListManifests(t *testing.T) {
	s := newScenario(t)
	ms, err := s.a.ListManifests(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 5 {
		t.Fatalf("every manifest, untagged ones included: got %d", len(ms))
	}
	m := map[string]core.Manifest{}
	for _, x := range ms {
		m[string(x.Digest)] = x
	}
	if v := m[s.v1]; !slices.Equal(v.TagNames(), []string{"latest", "v1"}) || !v.Created.Equal(t0) || !v.Updated.Equal(t0) || v.SizeBytes != 1000 || v.Platform != "linux/amd64" {
		t.Errorf("v1: %+v", v)
	}
	if ix := m[s.idx]; !slices.Equal(ix.Children, []core.Digest{core.Digest(s.c1), core.Digest(s.c2)}) || !ix.SizeIsBound {
		t.Errorf("index structure from the registry: %+v", ix)
	}
	if o := m[s.orphan]; !o.IsUntagged() || o.Created.IsZero() {
		t.Errorf("untagged manifests are listed by the API: %+v", o)
	}
	repos, err := s.a.ListRepositories(t.Context())
	if err != nil || !slices.Equal(repos, []string{"my-registry/team/app", "my-registry/web"}) {
		t.Errorf("catalog: %v %v", repos, err)
	}
	if _, err := s.a.ListManifests(t.Context(), "my-registry/absent"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent: %v", err)
	}
}

func TestContractDeleteAndUntag(t *testing.T) {
	s := newScenario(t)
	for i, want := range []providers.Outcome{providers.Deleted, providers.NoOp} {
		if got, err := s.a.Delete(t.Context(), repo, core.Digest(s.orphan)); err != nil || got != want {
			t.Errorf("delete #%d: %v %v", i+1, got, err)
		}
	}
	for i, want := range []providers.Outcome{providers.Untagged, providers.NoOp} {
		if got, err := s.a.Untag(t.Context(), repo, "latest"); err != nil || got != want {
			t.Errorf("untag #%d: %v %v", i+1, got, err)
		}
	}
	want := []string{
		"/v2/registries/my-registry/repositories/team%2Fapp/digests/" + s.orphan,
		"/v2/registries/my-registry/repositories/team%2Fapp/digests/" + s.orphan,
		"/v2/registries/my-registry/repositories/team%2Fapp/tags/latest",
		"/v2/registries/my-registry/repositories/team%2Fapp/tags/latest",
	}
	if !slices.Equal(s.do.deletes, want) {
		t.Errorf("deletes: %v", s.do.deletes)
	}
	if _, err := s.a.Delete(t.Context(), repo, "latest"); err == nil {
		t.Error("a tag is never a digest")
	}
	if _, err := s.a.Untag(t.Context(), repo, "../x"); err == nil {
		t.Error("invalid tag accepted")
	}
	if _, err := s.a.Delete(t.Context(), "my-registry/team/absent", core.Digest(s.orphan)); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent repository is an error, not a no-op: %v", err)
	}
	if _, err := s.a.Delete(t.Context(), "noregistry", core.Digest(s.v1)); err == nil {
		t.Error("repository without registry accepted")
	}
}

func TestContractPreflightProbes(t *testing.T) {
	s := newScenario(t)
	if _, err := s.a.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	if p, _, err := s.a.DeletePermission(t.Context(), repo); err != nil || p != providers.PermissionUnverifiable {
		t.Errorf("readable: %v %v", p, err)
	}
	if ok, err := s.a.RepositoryExists(t.Context(), "my-registry/absent"); err != nil || ok {
		t.Errorf("absent: %v %v", ok, err)
	}
	if d, err := s.a.ResolveTag(t.Context(), repo, "v1"); err != nil || string(d) != s.v1 {
		t.Errorf("resolve with the token as registry user and password: %v %v", d, err)
	}
	s.do.denied = true
	if p, _, err := s.a.DeletePermission(t.Context(), repo); err != nil || p != providers.PermissionDenied {
		t.Errorf("forbidden: %v %v", p, err)
	}
	s.do.denied = false
	bad, _ := New(Options{Endpoint: "registry.digitalocean.com", APIBase: s.a.apiBase, Token: "wrong"})
	if _, err := bad.Ping(t.Context()); !errors.Is(err, providers.ErrDenied) || !strings.Contains(err.Error(), "Unable to authenticate") {
		t.Errorf("bad token: %v", err)
	}
}

func TestFactory(t *testing.T) {
	env := providers.Env{Secrets: auth.NewResolver(func(k string) (string, bool) { return "x", k == "TOK" }, "")}
	r := &config.Registry{Name: "do", Endpoint: "registry.digitalocean.com", AuthRef: config.AuthRef{AuthType: "static-token", SecretRefs: map[string]config.SecretRef{"token": {Env: "TOK"}}}}
	if _, err := Factory(r, env); err != nil {
		t.Fatal(err)
	}
	r.AuthRef.SecretRefs["token"] = config.SecretRef{Env: "MISSING"}
	if _, err := Factory(r, env); err == nil {
		t.Error("missing token must fail")
	}
	cfg := `{"auths":{"registry.digitalocean.com":{"auth":"` + base64.StdEncoding.EncodeToString([]byte("dop_v1_x:dop_v1_x")) + `"}}}`
	dc := providers.Env{Secrets: auth.NewResolver(func(k string) (string, bool) { return cfg, k == "CFG" }, "")}
	r.AuthRef = config.AuthRef{AuthType: "docker-config", SecretRefs: map[string]config.SecretRef{"config": {Env: "CFG"}}}
	if _, err := Factory(r, dc); err != nil {
		t.Errorf("docker-config: %v", err)
	}
}
