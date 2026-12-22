package oci

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// fakeRegistry is a small in-memory OCI Distribution server for unit tests.
// It implements just what the adapter calls, with switches for failure modes.
type fakeRegistry struct {
	mu        sync.Mutex
	repos     map[string]*fakeRepo
	blobs     map[string][]byte
	deletes   bool   // storage.delete.enabled
	noCatalog bool   // /v2/_catalog returns 404
	pageSize  int    // tags/list and catalog page size (Link header)
	user, pw  string // basic auth when set
	token     string // bearer token flow when set (realm on the same server)
	throttle  int    // number of 429 responses to send before serving
	requests  []string
}

type fakeRepo struct {
	manifests map[string]fakeManifest // by digest
	tags      map[string]string       // tag -> digest
}

type fakeManifest struct {
	mediaType string
	body      []byte
}

func newFakeRegistry() *fakeRegistry {
	return &fakeRegistry{repos: map[string]*fakeRepo{}, blobs: map[string][]byte{}, deletes: true}
}

func digestOf(b []byte) string {
	s := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(s[:])
}

// addBlob stores content and returns its descriptor JSON fields.
func (f *fakeRegistry) addBlob(b []byte) (string, int) {
	d := digestOf(b)
	f.blobs[d] = b
	return d, len(b)
}

// addManifest stores a manifest in repo and tags it.
func (f *fakeRegistry) addManifest(repo, mediaType string, body any, tags ...string) string {
	b, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	r := f.repos[repo]
	if r == nil {
		r = &fakeRepo{manifests: map[string]fakeManifest{}, tags: map[string]string{}}
		f.repos[repo] = r
	}
	d := digestOf(b)
	r.manifests[d] = fakeManifest{mediaType: mediaType, body: b}
	for _, t := range tags {
		r.tags[t] = d
	}
	return d
}

// addImage pushes an image with one layer; created may be empty.
func (f *fakeRegistry) addImage(repo, created string, layer int, tags ...string) string {
	cfg := map[string]any{"os": "linux", "architecture": "amd64"}
	if created != "" {
		cfg["created"] = created
	}
	cb, _ := json.Marshal(cfg)
	cd, cs := f.addBlob(cb)
	ld, ls := f.addBlob([]byte(strings.Repeat("x", layer)))
	return f.addManifest(repo, "application/vnd.oci.image.manifest.v1+json", map[string]any{
		"schemaVersion": 2, "mediaType": "application/vnd.oci.image.manifest.v1+json",
		"config": map[string]any{"mediaType": "application/vnd.oci.image.config.v1+json", "digest": cd, "size": cs},
		"layers": []any{map[string]any{"mediaType": "application/vnd.oci.image.layer.v1.tar+gzip", "digest": ld, "size": ls}},
	}, tags...)
}

func (f *fakeRegistry) start(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return srv
}

func (f *fakeRegistry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	if r.URL.Path == "/token" {
		f.serveToken(w, r)
		return
	}
	if f.throttle > 0 {
		f.throttle--
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	if !f.authorized(w, r) {
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/v2/")
	switch {
	case r.URL.Path == "/v2/":
		w.WriteHeader(http.StatusOK)
	case path == "_catalog":
		f.serveCatalog(w, r)
	case strings.Contains(path, "/blobs/"):
		repo, ref, _ := strings.Cut(path, "/blobs/")
		f.serveBlob(w, repo, ref)
	case strings.HasSuffix(path, "/tags/list"):
		f.serveTags(w, r, strings.TrimSuffix(path, "/tags/list"))
	case strings.Contains(path, "/manifests/"):
		repo, ref, _ := strings.Cut(path, "/manifests/")
		f.serveManifest(w, r, repo, ref)
	default:
		writeErr(w, http.StatusNotFound, "UNSUPPORTED")
	}
}

func (f *fakeRegistry) authorized(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case f.token != "":
		if r.Header.Get("Authorization") == "Bearer "+f.token {
			return true
		}
		host := r.Host
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="http://%s/token",service="fake"`, host))
	case f.user != "":
		if u, p, ok := r.BasicAuth(); ok && u == f.user && p == f.pw {
			return true
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="fake"`)
	default:
		return true
	}
	writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
	return false
}

// serveToken issues the bearer token for valid basic credentials.
func (f *fakeRegistry) serveToken(w http.ResponseWriter, r *http.Request) {
	if u, p, ok := r.BasicAuth(); !ok || u != f.user || p != f.pw {
		writeErr(w, http.StatusUnauthorized, "UNAUTHORIZED")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"token": f.token})
}

func (f *fakeRegistry) serveCatalog(w http.ResponseWriter, r *http.Request) {
	if f.noCatalog {
		writeErr(w, http.StatusNotFound, "UNSUPPORTED")
		return
	}
	names := make([]string, 0, len(f.repos))
	for n := range f.repos {
		names = append(names, n)
	}
	f.page(w, r, "repositories", names)
}

func (f *fakeRegistry) serveTags(w http.ResponseWriter, r *http.Request, repo string) {
	rp := f.repos[repo]
	if rp == nil {
		writeErr(w, http.StatusNotFound, "NAME_UNKNOWN")
		return
	}
	tags := make([]string, 0, len(rp.tags))
	for t := range rp.tags {
		tags = append(tags, t)
	}
	f.page(w, r, "tags", tags)
}

// page writes a lexically ordered page after ?last= with a Link to the next one.
func (f *fakeRegistry) page(w http.ResponseWriter, r *http.Request, key string, items []string) {
	slices.Sort(items)
	if last := r.URL.Query().Get("last"); last != "" {
		i, _ := slices.BinarySearch(items, last)
		for i < len(items) && items[i] <= last {
			i++
		}
		items = items[i:]
	}
	if f.pageSize > 0 && len(items) > f.pageSize {
		items = items[:f.pageSize]
		next := *r.URL
		q := next.Query()
		q.Set("n", strconv.Itoa(f.pageSize))
		q.Set("last", items[len(items)-1])
		next.RawQuery = q.Encode()
		w.Header().Set("Link", fmt.Sprintf(`<%s>; rel="next"`, next.String()))
	}
	_ = json.NewEncoder(w).Encode(map[string]any{key: items})
}

func (f *fakeRegistry) serveBlob(w http.ResponseWriter, _ string, d string) {
	b, ok := f.blobs[d]
	if !ok {
		writeErr(w, http.StatusNotFound, "BLOB_UNKNOWN")
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	_, _ = w.Write(b)
}

func (f *fakeRegistry) serveManifest(w http.ResponseWriter, r *http.Request, repo, ref string) {
	rp := f.repos[repo]
	if rp == nil {
		writeErr(w, http.StatusNotFound, "NAME_UNKNOWN")
		return
	}
	d := ref
	if !strings.HasPrefix(ref, "sha256:") {
		d = rp.tags[ref]
	}
	m, ok := rp.manifests[d]
	if !ok {
		writeErr(w, http.StatusNotFound, "MANIFEST_UNKNOWN")
		return
	}
	switch r.Method {
	case http.MethodDelete:
		f.deleteManifest(w, rp, ref, d)
	case http.MethodHead, http.MethodGet:
		w.Header().Set("Content-Type", m.mediaType)
		w.Header().Set("Docker-Content-Digest", d)
		w.Header().Set("Content-Length", strconv.Itoa(len(m.body)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(m.body)
		}
	}
}

// deleteManifest mirrors distribution: by tag untags, by digest removes the
// manifest and every tag pointing to it.
func (f *fakeRegistry) deleteManifest(w http.ResponseWriter, rp *fakeRepo, ref, d string) {
	if !f.deletes {
		writeErr(w, http.StatusMethodNotAllowed, "UNSUPPORTED")
		return
	}
	if ref == d {
		delete(rp.manifests, d)
		for t, td := range rp.tags {
			if td == d {
				delete(rp.tags, t)
			}
		}
	} else {
		delete(rp.tags, ref)
	}
	w.Header().Set("Docker-Content-Digest", d)
	w.WriteHeader(http.StatusAccepted)
}

func writeErr(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]string{"code": code, "message": strings.ToLower(code)}}})
}

// deletedRequests lists the DELETE requests received.
func (f *fakeRegistry) deletedRequests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.requests {
		if strings.HasPrefix(r, "DELETE ") {
			out = append(out, r)
		}
	}
	return out
}
