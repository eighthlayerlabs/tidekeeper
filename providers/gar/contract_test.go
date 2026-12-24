package gar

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

	"golang.org/x/oauth2"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/ocitest"
)

// Contract tests: the adapter against an Artifact Registry REST v1 fake
// shaped after cloud.google.com/artifact-registry/docs/reference/rest
// (consulted 2026-12-17) and an in-memory Docker endpoint. Not validated
// against the real service.

const (
	accessToken = "ya29.fake"
	repo        = "my-project/apps/team/web"
	repoPath    = "/projects/my-project/locations/europe-west1/repositories/apps"
	pkgPath     = repoPath + "/packages/team%2Fweb"
)

var (
	amd64 = ocitest.Platform{OS: "linux", Arch: "amd64"}
	arm64 = ocitest.Platform{OS: "linux", Arch: "arm64"}
	t0    = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
)

type fakeAR struct {
	mu        sync.Mutex
	versions  []map[string]any
	tags      []map[string]string
	immutable bool
	granted   []string
	deleted   map[string]bool
	opPolls   int
	opFails   bool
	requests  []string
}

func (f *fakeAR) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
	if r.Header.Get("Authorization") != "Bearer "+accessToken {
		googleErr(w, 401, "UNAUTHENTICATED", "Request had invalid authentication credentials.")
		return
	}
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/v1")
	switch {
	case path == repoPath && r.Method == http.MethodGet:
		writeJSON(w, 200, map[string]any{
			"name": strings.TrimPrefix(repoPath, "/"), "format": "DOCKER",
			"dockerConfig":    map[string]bool{"immutableTags": f.immutable},
			"cleanupPolicies": map[string]any{"old": map[string]string{"id": "old", "action": "DELETE"}},
		})
	case path == repoPath+":testIamPermissions":
		var in struct{ Permissions []string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		var out []string
		for _, p := range in.Permissions {
			if slices.Contains(f.granted, p) {
				out = append(out, p)
			}
		}
		writeJSON(w, 200, map[string]any{"permissions": out})
	case path == pkgPath:
		writeJSON(w, 200, map[string]any{"name": strings.TrimPrefix(pkgPath, "/")})
	case path == pkgPath+"/versions":
		f.page(w, r, "versions", f.liveVersions())
	case path == pkgPath+"/tags":
		var items []map[string]any
		for _, t := range f.tags {
			items = append(items, map[string]any{"name": t["name"], "version": t["version"]})
		}
		f.page(w, r, "tags", items)
	case strings.HasPrefix(path, pkgPath+"/versions/") && r.Method == http.MethodDelete:
		f.deleteVersion(w, r, strings.TrimPrefix(path, pkgPath+"/versions/"))
	case strings.HasPrefix(path, pkgPath+"/tags/") && r.Method == http.MethodDelete:
		key := "tag:" + strings.TrimPrefix(path, pkgPath+"/tags/")
		if f.deleted[key] {
			googleErr(w, 404, "NOT_FOUND", "Requested entity was not found.")
			return
		}
		f.deleted[key] = true
		writeJSON(w, 200, map[string]any{})
	case path == "/projects/my-project/locations/europe-west1/operations/op-1":
		f.opPolls++
		op := map[string]any{"name": "projects/my-project/locations/europe-west1/operations/op-1", "done": true}
		if f.opFails {
			op["error"] = map[string]any{"code": 9, "message": "FAILED_PRECONDITION: tagged version is immutable"}
		}
		writeJSON(w, 200, op)
	default:
		googleErr(w, 404, "NOT_FOUND", "Requested entity was not found.")
	}
}

func (f *fakeAR) deleteVersion(w http.ResponseWriter, r *http.Request, id string) {
	if r.URL.Query().Get("force") != "true" {
		googleErr(w, 400, "FAILED_PRECONDITION", "tagged version: use force")
		return
	}
	if f.deleted[id] {
		googleErr(w, 404, "NOT_FOUND", "Requested entity was not found.")
		return
	}
	f.deleted[id] = true
	writeJSON(w, 200, map[string]any{"name": "projects/my-project/locations/europe-west1/operations/op-1", "done": false})
}

func (f *fakeAR) liveVersions() []map[string]any {
	var out []map[string]any
	for _, v := range f.versions {
		id := v["name"].(string)[strings.LastIndex(v["name"].(string), "/")+1:]
		if !f.deleted[id] {
			out = append(out, v)
		}
	}
	return out
}

// page serves pageSize items with nextPageToken (the token is the offset).
func (f *fakeAR) page(w http.ResponseWriter, r *http.Request, key string, items []map[string]any) {
	size := 2
	off := 0
	if tok := r.URL.Query().Get("pageToken"); tok != "" {
		off = int(tok[0] - '0')
	}
	end := min(off+size, len(items))
	out := map[string]any{key: items[off:end]}
	if end < len(items) {
		out["nextPageToken"] = string(rune('0' + end))
	}
	writeJSON(w, 200, out)
}

func googleErr(w http.ResponseWriter, code int, status, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]any{"code": code, "message": msg, "status": status}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type scenario struct {
	ar                      *fakeAR
	a                       *Adapter
	v1, idx, c1, c2, orphan string
}

func newScenario(t *testing.T) *scenario {
	t.Helper()
	reg := ocitest.New()
	reg.User, reg.Password = "oauth2accesstoken", accessToken
	s := &scenario{ar: &fakeAR{deleted: map[string]bool{}, granted: []string{"artifactregistry.versions.delete", "artifactregistry.tags.delete"}}}
	var n1, n2 int
	s.v1, _ = reg.Image(repo, "v1", amd64, "v1", "latest")
	s.c1, n1 = reg.Image(repo, "c1", amd64)
	s.c2, n2 = reg.Image(repo, "c2", arm64)
	s.idx, _ = reg.Index(repo, []ocitest.Child{{Digest: s.c1, Size: n1, Platform: amd64}, {Digest: s.c2, Size: n2, Platform: arm64}}, "multi")
	s.orphan, _ = reg.Image(repo, "orphan", amd64)
	for i, d := range []string{s.v1, s.idx, s.c1, s.c2, s.orphan} {
		s.ar.versions = append(s.ar.versions, map[string]any{
			"name":       strings.TrimPrefix(pkgPath, "/") + "/versions/" + d,
			"createTime": t0.Add(-time.Duration(10+i) * 24 * time.Hour).Format(time.RFC3339Nano),
			"updateTime": t0.Add(-time.Duration(i) * 24 * time.Hour).Format(time.RFC3339Nano),
			"metadata":   map[string]any{"imageSizeBytes": "1234", "mediaType": "application/vnd.oci.image.manifest.v1+json"},
		})
	}
	for _, t := range []struct{ name, d string }{{"latest", s.v1}, {"v1", s.v1}, {"multi", s.idx}} {
		s.ar.tags = append(s.ar.tags, map[string]string{
			"name":    strings.TrimPrefix(pkgPath, "/") + "/tags/" + t.name,
			"version": strings.TrimPrefix(pkgPath, "/") + "/versions/" + t.d,
		})
	}
	regSrv, apiSrv := httptest.NewServer(reg), httptest.NewServer(s.ar)
	t.Cleanup(regSrv.Close)
	t.Cleanup(apiSrv.Close)
	a, err := New(Options{
		Endpoint: strings.TrimPrefix(regSrv.URL, "http://"), PlainHTTP: true, Location: "europe-west1",
		APIBase: apiSrv.URL + "/v1", Tokens: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: accessToken}),
		Sleep: func(time.Duration) <-chan time.Time {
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

func TestContractListManifests(t *testing.T) {
	s := newScenario(t)
	ms, err := s.a.ListManifests(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 5 {
		t.Fatalf("want 5 versions, got %d", len(ms))
	}
	m := map[string]core.Manifest{}
	for _, x := range ms {
		m[string(x.Digest)] = x
	}
	v1 := m[s.v1]
	if !slices.Equal(v1.TagNames(), []string{"latest", "v1"}) || !v1.Created.Equal(t0.Add(-10*24*time.Hour)) || !v1.Updated.Equal(t0) || v1.SizeBytes != 1234 {
		t.Errorf("v1: %+v", v1)
	}
	if ix := m[s.idx]; !slices.Equal(ix.Children, []core.Digest{core.Digest(s.c1), core.Digest(s.c2)}) {
		t.Errorf("index: %+v", ix)
	}
	if v1.Immutable {
		t.Error("immutable tags are off")
	}
	s.ar.immutable = true
	ms, _ = s.a.ListManifests(t.Context(), repo)
	for _, x := range ms {
		if x.Immutable != (len(x.Tags) > 0) {
			t.Errorf("with immutable tags, exactly the tagged manifests are immutable: %+v", x)
		}
	}
	if _, err := s.a.ListManifests(t.Context(), "my-project/apps/absent"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent image: %v", err)
	}
	if _, err := s.a.ListManifests(t.Context(), "my-project/web"); err == nil {
		t.Error("pkg.dev repositories need <project>/<repository>/<image>")
	}
}

func TestContractDeleteAndUntag(t *testing.T) {
	s := newScenario(t)
	if got, err := s.a.Delete(t.Context(), repo, core.Digest(s.orphan)); err != nil || got != providers.Deleted {
		t.Fatalf("delete: %v %v", got, err)
	}
	if s.ar.opPolls != 1 {
		t.Errorf("the delete operation is polled until done: %d polls", s.ar.opPolls)
	}
	if got, err := s.a.Delete(t.Context(), repo, core.Digest(s.orphan)); err != nil || got != providers.NoOp {
		t.Errorf("again: %v %v", got, err)
	}
	s.ar.opFails = true
	if _, err := s.a.Delete(t.Context(), repo, core.Digest(s.v1)); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Errorf("a failed operation is an error: %v", err)
	}
	for i, want := range []providers.Outcome{providers.Untagged, providers.NoOp} {
		if got, err := s.a.Untag(t.Context(), repo, "latest"); err != nil || got != want {
			t.Errorf("untag #%d: %v %v", i+1, got, err)
		}
	}
	if _, err := s.a.Delete(t.Context(), repo, "v1"); err == nil {
		t.Error("a tag is never a digest")
	}
	if _, err := s.a.Delete(t.Context(), "my-project/apps/team/absent", core.Digest(s.orphan)); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent repository is an error, not a no-op: %v", err)
	}
}

func TestContractPreflightProbes(t *testing.T) {
	s := newScenario(t)
	if p, _, err := s.a.DeletePermission(t.Context(), repo); err != nil || p != providers.PermissionGranted {
		t.Errorf("granted: %v %v", p, err)
	}
	s.ar.granted = []string{"artifactregistry.tags.delete"}
	if p, _, err := s.a.DeletePermission(t.Context(), repo); err != nil || p != providers.PermissionDenied {
		t.Errorf("denied: %v %v", p, err)
	}
	if ok, err := s.a.RepositoryExists(t.Context(), repo); err != nil || !ok {
		t.Errorf("exists: %v %v", ok, err)
	}
	if ok, err := s.a.RepositoryExists(t.Context(), "my-project/apps/absent"); err != nil || ok {
		t.Errorf("absent: %v %v", ok, err)
	}
	if _, err := s.a.Ping(t.Context()); err != nil {
		t.Errorf("ping: %v", err)
	}
	if d, err := s.a.ResolveTag(t.Context(), repo, "v1"); err != nil || string(d) != s.v1 {
		t.Errorf("resolve with the access token on the Docker endpoint: %v %v", d, err)
	}
	bad, _ := New(Options{Endpoint: "europe-west1-docker.pkg.dev", APIBase: s.a.apiBase, Tokens: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "wrong"})})
	if _, err := bad.RepositoryExists(t.Context(), repo); !errors.Is(err, providers.ErrDenied) || !strings.Contains(err.Error(), "UNAUTHENTICATED") {
		t.Errorf("bad token: %v", err)
	}
}

func TestLocations(t *testing.T) {
	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "x"})
	for host, want := range map[string][2]string{
		"europe-west1-docker.pkg.dev": {"europe-west1", ""}, "us-docker.pkg.dev": {"us", ""},
		"gcr.io": {"us", "gcr.io"}, "eu.gcr.io": {"europe", "eu.gcr.io"}, "asia.gcr.io": {"asia", "asia.gcr.io"},
	} {
		a, err := New(Options{Endpoint: host, Tokens: ts})
		if err != nil || a.location != want[0] {
			t.Errorf("%s: %v %v", host, a, err)
			continue
		}
		if want[1] != "" {
			l, err := a.parse("my-project/team/web")
			if err != nil || l.repository != want[1] || l.pkg != "team/web" {
				t.Errorf("%s: gcr.io repositories are named after the host: %+v %v", host, l, err)
			}
		}
	}
	if _, err := New(Options{Endpoint: "example.com", Tokens: ts}); err == nil {
		t.Error("unknown host accepted")
	}
}

func TestTokenSources(t *testing.T) {
	dir := t.TempDir()
	external := filepath.Join(dir, "wif.json")
	key := filepath.Join(dir, "key.json")
	writeFile(t, external, `{"type":"external_account","audience":"//iam.googleapis.com/projects/1/locations/global/workloadIdentityPools/p/providers/k","subject_token_type":"urn:ietf:params:oauth:token-type:jwt","token_url":"https://sts.googleapis.com/v1/token","credential_source":{"file":"/var/run/service-account/token"}}`)
	writeFile(t, key, `{"type":"service_account","project_id":"p","private_key_id":"1","private_key":"-----BEGIN PRIVATE KEY-----\nMIIB\n-----END PRIVATE KEY-----\n","client_email":"sa@p.iam.gserviceaccount.com","client_id":"1","token_uri":"https://oauth2.googleapis.com/token"}`)
	envWith := func(vars map[string]string) providers.Env {
		return providers.Env{Secrets: auth.NewResolver(func(k string) (string, bool) { v, ok := vars[k]; return v, ok }, "")}
	}
	cases := []struct {
		name string
		a    config.AuthRef
		vars map[string]string
		ok   bool
	}{
		{"wif config", config.AuthRef{AuthType: "workload-identity"}, map[string]string{"GOOGLE_APPLICATION_CREDENTIALS": external}, true},
		{"metadata server", config.AuthRef{AuthType: "workload-identity"}, nil, true},
		{"a key is not federation", config.AuthRef{AuthType: "workload-identity"}, map[string]string{"GOOGLE_APPLICATION_CREDENTIALS": key}, false},
		{"managed identity", config.AuthRef{AuthType: "managed-identity"}, nil, true},
		{"key file", config.AuthRef{AuthType: "key-file", SecretRefs: map[string]config.SecretRef{"keyFile": {File: key}}}, nil, true},
		{"federation is not a key", config.AuthRef{AuthType: "key-file", SecretRefs: map[string]config.SecretRef{"keyFile": {File: external}}}, nil, false},
		{"static token", config.AuthRef{AuthType: "static-token", SecretRefs: map[string]config.SecretRef{"token": {Env: "TOK"}}}, map[string]string{"TOK": "ya29"}, true},
		{"unsupported", config.AuthRef{AuthType: "basic"}, nil, false},
	}
	for _, c := range cases {
		_, err := tokenSource(t.Context(), c.a, envWith(c.vars))
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	r := &config.Registry{Name: "gar", Endpoint: "europe-west1-docker.pkg.dev", AuthRef: config.AuthRef{AuthType: "managed-identity"}}
	if _, err := Factory(r, envWith(nil)); err != nil {
		t.Errorf("factory: %v", err)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
