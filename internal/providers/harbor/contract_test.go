package harbor

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// Contract tests: the adapter against responses recorded from a live
// Harbor v2.16.0 (make harbor-up, 2026-12-23) in test/fixtures/http/harbor.
// `make test-contract` runs every TestContract*; `make test-harbor` runs
// the same behaviour against the live Harbor.

const (
	user, pass = "robot$demo+tidekeeper", "s3cret"
	readerUser = "robot$demo+reader"
	childAMD   = "sha256:c025a9f9f0b3f9291dcbb401b3cfb8aacce2e48180e1c53a8bbbb95582425554"
	childARM   = "sha256:9604337384ef24b49f2f027f4f560c34d7ed7dafaf1168ec35a0e4e5f7813098"
	index      = "sha256:51f149dae089cff65f3a5f36939be7aaaa3034e4d04990977b6775878167f048"
	lockedDig  = "sha256:1c5b9afac6e4d74c7d6bd05622ac77d9d7647d6553171761c5a17ce5e80ea2d7"
	deletable  = "sha256:0feaa361ccaa3a0f0b0c5c5e1b6e5a2d0f5b1c9a7e3d2f1a0b9c8d7e6f5a4b3c"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "test", "fixtures", "http", "harbor", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// recorded returns a recorded error: the body and the status on the last line.
func recorded(t *testing.T, name string) (int, []byte) {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(string(fixture(t, name))), "\n")
	var status int
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &status); err != nil {
		t.Fatal(err)
	}
	return status, []byte(lines[0])
}

// fakeHarbor serves the recorded responses and remembers what was removed.
type fakeHarbor struct {
	t        *testing.T
	mu       sync.Mutex
	removed  map[string]bool
	requests []string // RequestURI of every API call
}

func (f *fakeHarbor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.RequestURI)
	u, p, ok := r.BasicAuth()
	if !ok || (u != user && u != readerUser) || p != pass {
		writeJSON(w, http.StatusUnauthorized, []byte(`{"errors":[{"code":"UNAUTHORIZED","message":"unauthorized"}]}`))
		return
	}
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v2.0")
	if r.Method == http.MethodDelete {
		f.delete(w, path, u)
		return
	}
	q := r.URL.Query()
	if page := q.Get("page"); page != "" && page != "1" && !strings.HasSuffix(path, "/api/artifacts") {
		writeJSON(w, 200, []byte(`[]`)) // single-page listings
		return
	}
	switch {
	case path == "/projects":
		writeJSON(w, 200, fixture(f.t, "projects.json"))
	case path == "/projects/demo/repositories" && q.Get("q") == "":
		writeJSON(w, 200, fixture(f.t, "repositories.json"))
	case path == "/projects/demo/repositories" && q.Get("q") == "name=demo/api":
		writeJSON(w, 200, fixture(f.t, "repository-filter.json"))
	case path == "/projects/demo/repositories":
		writeJSON(w, 200, []byte(`[]`))
	case path == "/projects/team/repositories" && q.Get("q") == "name=team/web/frontend":
		writeJSON(w, 200, []byte(`[{"id":9,"name":"team/web/frontend","project_id":3}]`))
	case path == "/projects/library/repositories": // public project, seen live: 200 []
		writeJSON(w, 200, []byte(`[]`))
	case strings.HasPrefix(path, "/projects/demo2/"): // another team's private project
		writeJSON(w, http.StatusForbidden, fixture(f.t, "error-403.json"))
	case path == "/projects/demo/repositories/api/artifacts":
		f.artifactsPage(w, q)
	case path == "/projects/demo/repositories/api/artifacts/"+childAMD:
		writeJSON(w, 200, fixture(f.t, "artifact-child-c025a9f9f0b3.json"))
	case path == "/projects/demo/repositories/api/artifacts/"+childARM:
		writeJSON(w, 200, fixture(f.t, "artifact-child-9604337384ef.json"))
	case path == "/projects/demo/repositories/locked/artifacts":
		writeJSON(w, 200, fixture(f.t, "artifacts-immutable.json"))
	case path == "/users/current/permissions" && q.Get("scope") == "/project/2" && q.Get("relative") == "true":
		f.permissions(w, u)
	default:
		writeJSON(w, http.StatusNotFound, fixture(f.t, "error-404.json"))
	}
}

func (f *fakeHarbor) artifactsPage(w http.ResponseWriter, q map[string][]string) {
	if q["with_tag"][0] != "true" || q["with_immutable_status"][0] != "true" || q["page_size"][0] != "2" {
		f.t.Errorf("artifacts query %v", q)
	}
	page := q["page"][0]
	if page != "1" && page != "2" {
		writeJSON(w, 200, []byte(`[]`))
		return
	}
	for _, line := range strings.Split(string(fixture(f.t, "artifacts-api-page"+page+".headers")), "\n") {
		if k, v, ok := strings.Cut(line, ": "); ok && strings.EqualFold(k, "link") {
			w.Header().Set("Link", strings.TrimSpace(v))
		}
	}
	writeJSON(w, 200, fixture(f.t, "artifacts-api-page"+page+".json"))
}

func (f *fakeHarbor) permissions(w http.ResponseWriter, u string) {
	body := fixture(f.t, "permissions-writer.json")
	if u == readerUser {
		var perms []map[string]string
		if err := json.Unmarshal(body, &perms); err != nil {
			f.t.Fatal(err)
		}
		perms = slices.DeleteFunc(perms, func(p map[string]string) bool { return p["action"] == "delete" })
		body, _ = json.Marshal(perms)
	}
	writeJSON(w, 200, body)
}

func (f *fakeHarbor) delete(w http.ResponseWriter, path, u string) {
	if u == readerUser {
		writeJSON(w, http.StatusForbidden, fixture(f.t, "error-403.json"))
		return
	}
	switch path {
	case "/projects/demo/repositories/api/artifacts/" + childAMD:
		status, body := recorded(f.t, "error-412-referenced.raw")
		writeJSON(w, status, body)
		return
	case "/projects/demo/repositories/locked/artifacts/" + lockedDig:
		status, body := recorded(f.t, "error-412-immutable.raw")
		writeJSON(w, status, body)
		return
	case "/projects/demo/repositories/locked/artifacts/locked-1/tags/locked-1":
		status, body := recorded(f.t, "error-412-immutable-untag.raw")
		writeJSON(w, status, body)
		return
	}
	if f.removed[path] || strings.HasPrefix(path, "/projects/demo/repositories/absent/") {
		writeJSON(w, http.StatusNotFound, fixture(f.t, "error-404.json"))
		return
	}
	f.removed[path] = true
	w.WriteHeader(http.StatusOK)
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func newFake(t *testing.T) (*fakeHarbor, *httptest.Server) {
	f := &fakeHarbor{t: t, removed: map[string]bool{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func fakeAdapter(t *testing.T, srv *httptest.Server, username string) *Adapter {
	t.Helper()
	a, err := New(Options{Endpoint: strings.TrimPrefix(srv.URL, "http://"), PlainHTTP: true, Username: username, Password: pass, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestContractListManifests(t *testing.T) {
	f, srv := newFake(t)
	ms, err := fakeAdapter(t, srv, user).ListManifests(t.Context(), "demo/api")
	if err != nil {
		t.Fatal(err)
	}
	// 3 tagged images and an index over two pages, plus the index's two
	// untagged children fetched by digest.
	if len(ms) != 6 {
		t.Fatalf("want 6 manifests, got %d", len(ms))
	}
	byDigest := map[string]core.Manifest{}
	for _, m := range ms {
		byDigest[string(m.Digest)] = m
	}
	ix := byDigest[index]
	if !slices.Equal(ix.Children, []core.Digest{childAMD, childARM}) || !ix.SizeIsBound || ix.MediaType != "application/vnd.oci.image.index.v1+json" {
		t.Errorf("index: %+v", ix)
	}
	if !slices.Equal(ix.TagNames(), []string{"release-1"}) {
		t.Errorf("index tags: %v", ix.TagNames())
	}
	child := byDigest[childARM]
	if child.Platform != "linux/arm64" || len(child.Tags) != 0 || child.LastPulled != nil {
		t.Errorf("child (never pulled: pull_time 0001-01-01 is unknown): %+v", child)
	}
	if want := time.Date(2026, 12, 23, 22, 40, 29, 617e6, time.UTC); !ix.Created.Equal(want) {
		t.Errorf("created is the push time: got %s want %s", ix.Created, want)
	}
	if ix.LastPulled == nil || ix.Updated.Before(ix.Created) {
		t.Errorf("index dates: %+v", ix)
	}
	if ix.Tags[0].Created.IsZero() || ix.Updated != ix.Tags[0].Created {
		t.Errorf("updated is the latest tag push: %+v", ix)
	}
	var pages []string
	for _, r := range f.requests {
		if strings.Contains(r, "/repositories/api/artifacts?") {
			pages = append(pages, r)
		}
	}
	if len(pages) != 2 {
		t.Errorf("want 2 artifact pages (Link rel=next, then rel=prev only), got %v", pages)
	}
}

func TestContractImmutable(t *testing.T) {
	_, srv := newFake(t)
	a := fakeAdapter(t, srv, user)
	ms, err := a.ListManifests(t.Context(), "demo/locked")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 1 || !ms[0].Immutable {
		t.Fatalf("an immutable tag makes the artifact immutable: %+v", ms)
	}
	_, err = a.Delete(t.Context(), "demo/locked", lockedDig)
	if !errors.Is(err, errPrecondition) || !strings.Contains(err.Error(), "configured as immutable") {
		t.Errorf("delete: want Harbor's 412 with its message, got %v", err)
	}
	if _, err := a.Untag(t.Context(), "demo/locked", "locked-1"); !errors.Is(err, errPrecondition) {
		t.Errorf("untag: want 412, got %v", err)
	}
}

func TestContractCatalog(t *testing.T) {
	_, srv := newFake(t)
	repos, err := fakeAdapter(t, srv, user).ListRepositories(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(repos, []string{"demo/api", "demo/web"}) {
		t.Errorf("repositories: %v", repos)
	}
}

func TestContractDeleteAndUntag(t *testing.T) {
	f, srv := newFake(t)
	a := fakeAdapter(t, srv, user)
	for i, want := range []providers.Outcome{providers.Deleted, providers.NoOp} {
		if got, err := a.Delete(t.Context(), "demo/api", deletable); err != nil || got != want {
			t.Errorf("delete #%d: got %v %v, want %v", i+1, got, err, want)
		}
	}
	for i, want := range []providers.Outcome{providers.Untagged, providers.NoOp} {
		if got, err := a.Untag(t.Context(), "team/web/frontend", "v1"); err != nil || got != want {
			t.Errorf("untag #%d: got %v %v, want %v", i+1, got, err, want)
		}
	}
	if _, err := a.Delete(t.Context(), "demo/absent", deletable); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent repository is an error, not a no-op: %v", err)
	}
	if !slices.Contains(f.requests, "DELETE /api/v2.0/projects/team/repositories/web%252Ffrontend/artifacts/v1/tags/v1") {
		t.Errorf("nested repository names are encoded twice: %v", f.requests)
	}
	if _, err := a.Delete(t.Context(), "demo/api", childAMD); !errors.Is(err, errPrecondition) || !strings.Contains(err.Error(), "referenced by others") {
		t.Errorf("delete of an index child: want 412, got %v", err)
	}
	if _, err := a.Delete(t.Context(), "demo/api", "v1"); err == nil {
		t.Error("a tag must never reach the delete endpoint")
	}
	if _, err := a.Untag(t.Context(), "demo/api", "bad tag"); err == nil {
		t.Error("invalid tag accepted")
	}
	if _, err := a.Delete(t.Context(), "noproject", deletable); err == nil {
		t.Error("repository without project accepted")
	}
	r := fakeAdapter(t, srv, readerUser)
	if _, err := r.Delete(t.Context(), "demo/api", deletable); !errors.Is(err, providers.ErrDenied) {
		t.Errorf("reader: want ErrDenied, got %v", err)
	}
}

func TestContractPreflightProbes(t *testing.T) {
	_, srv := newFake(t)
	a := fakeAdapter(t, srv, user)
	if ok, err := a.RepositoryExists(t.Context(), "demo/api"); err != nil || !ok {
		t.Errorf("exists: %v %v", ok, err)
	}
	if ok, err := a.RepositoryExists(t.Context(), "demo/absent"); err != nil || ok {
		t.Errorf("absent: %v %v", ok, err)
	}
	if _, err := a.RepositoryExists(t.Context(), "demo2/x"); !errors.Is(err, providers.ErrDenied) {
		t.Errorf("project not visible: want ErrDenied, got %v", err)
	}
	if p, detail, err := a.DeletePermission(t.Context(), "demo/api"); err != nil || p != providers.PermissionGranted || !strings.Contains(detail, "tag:delete") {
		t.Errorf("writer: %v %q %v", p, detail, err)
	}
	if p, _, err := fakeAdapter(t, srv, readerUser).DeletePermission(t.Context(), "demo/api"); err != nil || p != providers.PermissionDenied {
		t.Errorf("reader: %v %v", p, err)
	}
	if _, err := a.ListManifests(t.Context(), "demo/nope"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent repository: want ErrRepositoryNotFound, got %v", err)
	}
}

func TestContractAuthFailures(t *testing.T) {
	_, srv := newFake(t)
	a, err := New(Options{Endpoint: strings.TrimPrefix(srv.URL, "http://"), PlainHTTP: true, Username: user, Password: "wrong"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ListRepositories(t.Context()); !errors.Is(err, providers.ErrDenied) {
		t.Errorf("want ErrDenied, got %v", err)
	}
}
