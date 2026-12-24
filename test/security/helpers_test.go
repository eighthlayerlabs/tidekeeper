//go:build security

// Package security holds black-box tests of tidekeeper's security
// invariants (make test-security). Each test names the invariant it
// guards; they use only local servers.
package security

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

var refTime = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)

// run executes the tidekeeper-oci CLI in process with env as the whole
// environment.
func run(t *testing.T, env map[string]string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errb bytes.Buffer
	b := cli.Binary{Name: "tidekeeper-oci", Providers: []string{"oci"}, Adapters: map[string]providers.Factory{"oci": oci.Factory}}
	lookup := func(k string) (string, bool) {
		if k == "XDG_STATE_HOME" {
			return t.TempDir(), true
		}
		v, ok := env[k]
		return v, ok
	}
	code = cli.RunWith(b, args, cli.Runtime{Stdout: &out, Stderr: &errb, LookupEnv: lookup, Clock: clock.Fixed(refTime)})
	return out.String(), errb.String(), code
}

// write creates dir/name with mode 0600 and returns its path.
func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// recorder is a server that records every request it receives.
type recorder struct {
	mu       sync.Mutex
	requests []*http.Request
	srv      *httptest.Server
}

func newRecorder(t *testing.T, h http.HandlerFunc) *recorder {
	t.Helper()
	r := &recorder{}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		r.requests = append(r.requests, req.Clone(req.Context()))
		r.mu.Unlock()
		if h != nil {
			h(w, req)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *recorder) host() string { return strings.TrimPrefix(r.srv.URL, "http://") }

func (r *recorder) seen() []*http.Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*http.Request(nil), r.requests...)
}

func (r *recorder) methods() []string {
	var out []string
	for _, req := range r.seen() {
		out = append(out, req.Method+" "+req.URL.Path)
	}
	return out
}
