package acr

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const fixtures = "../../test/fixtures/http/acr/"

// fakeACR serves the ACR data plane from fixtures with ACR's auth model:
// every endpoint challenges with Bearer; /oauth2/exchange turns an Entra
// token into a refresh token; /oauth2/token issues access tokens for a
// refresh token (POST) or for basic credentials (GET).
type fakeACR struct {
	t  *testing.T
	mu sync.Mutex

	entraToken string // accepted by /oauth2/exchange
	user, pw   string // accepted by GET /oauth2/token
	refresh    string // issued by /oauth2/exchange
	access     string // issued by /oauth2/token

	throttle  int  // 429 responses to send before serving
	failures  int  // 503 responses to send before serving
	noCatalog bool // catalog denied (scope-map token)
	exchanges int
	deleted   map[string]bool // digests and repo:tag removed
	calls     []string
}

func newFakeACR(t *testing.T) *fakeACR {
	exp := time.Now().Add(3 * time.Hour).Unix()
	return &fakeACR{
		t: t, entraToken: "entra-token", user: "tidekeeper-token", pw: "token-password",
		refresh: fakeJWT(exp), access: "acr-access", deleted: map[string]bool{},
	}
}

// fakeJWT builds an unsigned JWT with an exp claim (only the claim is read).
func fakeJWT(exp int64) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(fmt.Sprintf(`{"exp":%d}`, exp))) + ".sig"
}

func (f *fakeACR) start() *httptest.Server {
	srv := httptest.NewServer(f)
	f.t.Cleanup(srv.Close)
	return srv
}

func (f *fakeACR) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	switch {
	case r.URL.Path == "/oauth2/exchange":
		f.serveExchange(w, r)
	case r.URL.Path == "/oauth2/token":
		f.serveToken(w, r)
	case f.throttle > 0:
		f.throttle--
		w.Header().Set("Retry-After", "0")
		f.fixture(w, http.StatusTooManyRequests, "error-too-many-requests.json")
	case f.failures > 0:
		f.failures--
		w.WriteHeader(http.StatusServiceUnavailable)
	case r.Header.Get("Authorization") != "Bearer "+f.access:
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="http://%s/oauth2/token",service="%s",scope="repository:team/web:metadata_read"`, r.Host, r.Host))
		f.fixture(w, http.StatusUnauthorized, "error-unauthorized.json")
	default:
		f.serveData(w, r)
	}
}

func (f *fakeACR) serveExchange(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.PostForm.Get("grant_type") != "access_token" || r.PostForm.Get("access_token") != f.entraToken || r.PostForm.Get("service") != r.Host {
		f.fixture(w, http.StatusUnauthorized, "error-unauthorized.json")
		return
	}
	f.exchanges++
	_ = json.NewEncoder(w).Encode(map[string]string{"refresh_token": f.refresh})
}

func (f *fakeACR) serveToken(w http.ResponseWriter, r *http.Request) {
	ok := false
	switch r.Method {
	case http.MethodPost:
		ok = r.ParseForm() == nil && r.PostForm.Get("grant_type") == "refresh_token" && r.PostForm.Get("refresh_token") == f.refresh && r.PostForm.Get("scope") != ""
	case http.MethodGet:
		u, p, has := r.BasicAuth()
		ok = has && u == f.user && p == f.pw
	}
	if !ok {
		f.fixture(w, http.StatusUnauthorized, "error-unauthorized.json")
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"access_token": f.access})
}

func (f *fakeACR) serveData(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case p == "/v2/":
		w.WriteHeader(http.StatusOK)
	case p == "/v2/team/web/tags/list":
		_ = json.NewEncoder(w).Encode(map[string]any{"name": "team/web", "tags": []string{"v1.0.0"}})
	case p == "/acr/v1/_catalog" && f.noCatalog:
		f.fixture(w, http.StatusUnauthorized, "error-denied.json")
	case p == "/acr/v1/_catalog" && r.URL.Query().Get("last") == "":
		w.Header().Set("Link", `</acr/v1/_catalog?last=team%2Fweb&n=2&orderby=>; rel="next"`)
		f.fixture(w, http.StatusOK, "catalog-page1.json")
	case p == "/acr/v1/_catalog":
		f.fixture(w, http.StatusOK, "catalog-page2.json")
	case p == "/acr/v1/team/web/_manifests" && r.URL.Query().Get("last") == "":
		w.Header().Set("Link", `</acr/v1/team/web/_manifests?last=x&n=5>; rel="next"`)
		f.fixture(w, http.StatusOK, "manifests-page1.json")
	case p == "/acr/v1/team/web/_manifests":
		f.fixture(w, http.StatusOK, "manifests-page2.json")
	case p == "/acr/v1/team/web/_tags" && r.Method == http.MethodGet:
		f.fixture(w, http.StatusOK, "tags.json")
	case strings.HasPrefix(p, "/acr/v1/team/web/_tags/") && r.Method == http.MethodDelete:
		f.deleteOnce(w, "team/web:"+strings.TrimPrefix(p, "/acr/v1/team/web/_tags/"))
	case strings.HasPrefix(p, "/v2/team/web/manifests/"):
		f.serveManifest(w, r, strings.TrimPrefix(p, "/v2/team/web/manifests/"))
	default:
		f.fixture(w, http.StatusNotFound, "error-name-unknown.json")
	}
}

// serveManifest answers HEAD (resolve before delete) and DELETE by digest.
func (f *fakeACR) serveManifest(w http.ResponseWriter, r *http.Request, digest string) {
	if f.deleted[digest] {
		f.fixture(w, http.StatusNotFound, "error-manifest-unknown.json")
		return
	}
	switch r.Method {
	case http.MethodHead, http.MethodGet:
		body := `{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json","config":{"mediaType":"application/vnd.docker.container.image.v1+json","size":1,"digest":"sha256:` + strings.Repeat("0", 64) + `"},"layers":[]}`
		w.Header().Set("Content-Type", "application/vnd.docker.distribution.manifest.v2+json")
		w.Header().Set("Docker-Content-Digest", digest)
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(body))
		}
	case http.MethodDelete:
		f.deleted[digest] = true
		w.WriteHeader(http.StatusAccepted)
	}
}

func (f *fakeACR) deleteOnce(w http.ResponseWriter, key string) {
	if f.deleted[key] {
		f.fixture(w, http.StatusNotFound, "error-manifest-unknown.json")
		return
	}
	f.deleted[key] = true
	w.WriteHeader(http.StatusAccepted)
}

func (f *fakeACR) fixture(w http.ResponseWriter, status int, name string) {
	b, err := os.ReadFile(filepath.Join(fixtures, name))
	if err != nil {
		f.t.Errorf("fixture %s: %v", name, err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
