package snapshots

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

var snap = usage.Snapshot{
	Version: 1, Source: "prod-eu", CollectedAt: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), Complete: true,
	References: []usage.Use{{Registry: "registry.example.com", Repository: "app", Digest: "sha256:a"}},
}

func TestParseRef(t *testing.T) {
	r, err := ParseRef("registry.example.com:5000/tidekeeper/usage:prod-eu")
	if err != nil || r != (Ref{Host: "registry.example.com:5000", Repository: "tidekeeper/usage", Tag: "prod-eu"}) || r.String() != "registry.example.com:5000/tidekeeper/usage:prod-eu" {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range []string{
		"tidekeeper/usage:prod", "registry.example.com/usage", "registry.example.com/usage@sha256:" + strings.Repeat("a", 64), "", "UPPER/x:y",
	} {
		if _, err := ParseRef(bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

// memStore is an in-memory providers.ArtifactStore.
type memStore struct{ data map[string][]byte }

func (m *memStore) PushArtifact(_ context.Context, repo, tag, mediaType string, data []byte) (core.Digest, error) {
	m.data[repo+":"+tag+":"+mediaType] = data
	return "sha256:x", nil
}

func (m *memStore) FetchArtifact(_ context.Context, repo, tag, mediaType string, _ int64) ([]byte, core.Digest, error) {
	d, ok := m.data[repo+":"+tag+":"+mediaType]
	if !ok {
		return nil, "", errors.New("not found")
	}
	return d, "sha256:x", nil
}

func TestPublishAndFetchOCI(t *testing.T) {
	store := &memStore{data: map[string][]byte{}}
	ref := Ref{Host: "r.example.com", Repository: "tidekeeper/usage", Tag: "prod-eu"}
	if _, err := Publish(context.Background(), store, ref, snap); err != nil {
		t.Fatal(err)
	}
	got, err := FetchOCI(context.Background(), store, ref)
	if err != nil || got.Source != "prod-eu" || len(got.References) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := FetchOCI(context.Background(), store, Ref{Repository: "x", Tag: "y"}); err == nil {
		t.Fatal("missing artifact must fail")
	}
	store.data["bad:t:"+MediaType] = []byte(`{"version":9}`)
	if _, err := FetchOCI(context.Background(), store, Ref{Repository: "bad", Tag: "t"}); err == nil {
		t.Fatal("unsupported snapshot version must fail")
	}
}

func TestFetchHTTPS(t *testing.T) {
	body, _ := Encode(snap)
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) })
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", http.StatusFound) })
	mux.HandleFunc("/missing", http.NotFound)
	mux.HandleFunc("/huge", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":1,"source":"`))
		_, _ = w.Write([]byte(strings.Repeat("a", MaxBytes)))
	})
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	client := HTTPClient()
	client.Transport = srv.Client().Transport // trust the test CA
	ctx := context.Background()
	if got, err := FetchHTTPS(ctx, client, srv.URL+"/ok"); err != nil || got.Source != "prod-eu" {
		t.Fatalf("%+v %v", got, err)
	}
	for path, want := range map[string]string{"/redirect": "redirect", "/missing": "404", "/huge": "larger"} {
		if _, err := FetchHTTPS(ctx, client, srv.URL+path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", path, err)
		}
	}
	if _, err := FetchHTTPS(ctx, client, "http://example.com/u.json"); err == nil || !strings.Contains(err.Error(), "only https") {
		t.Fatalf("plain http: %v", err)
	}
}
