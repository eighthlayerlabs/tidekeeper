package metrics

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExposition(t *testing.T) {
	r := New()
	r.Describe("tk_runs_total", "Runs by result.", Counter)
	r.Describe("tk_last", "Last \\ run\nnote.", Gauge)
	r.Describe("tk_unused", "Never set.", Gauge)
	r.Add("tk_runs_total", 1, "result", "ok")
	r.Add("tk_runs_total", 2, "result", "ok")
	r.Add("tk_runs_total", 1, "result", `fa"il\ed`+"\n")
	r.Set("tk_last", 1.5e9)
	r.Set("tk_last", 1798120000.25)
	srv := httptest.NewServer(r.Handler())
	defer srv.Close()
	get, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	resp, err := http.DefaultClient.Do(get)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	b := string(raw)
	want := "# HELP tk_last Last \\\\ run\\nnote.\n# TYPE tk_last gauge\ntk_last 1.79812000025e+09\n" +
		"# HELP tk_runs_total Runs by result.\n# TYPE tk_runs_total counter\n" +
		"tk_runs_total{result=\"fa\\\"il\\\\ed\\n\"} 1\ntk_runs_total{result=\"ok\"} 3\n"
	if b != want {
		t.Errorf("got\n%s\nwant\n%s", b, want)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain; version=0.0.4") {
		t.Errorf("content type %q", ct)
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL, nil)
	post, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = post.Body.Close()
	if post.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", post.StatusCode)
	}
}

func TestMisuse(t *testing.T) {
	r := New()
	r.Describe("tk_g", "A gauge.", Gauge)
	defer func() {
		if recover() == nil {
			t.Error("adding to a gauge must panic")
		}
	}()
	r.Add("tk_g", 1)
}
