package usage

import (
	"bytes"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

const dg = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParseReference(t *testing.T) {
	tests := []struct {
		in   string
		want Reference
	}{
		{"nginx", Reference{Registry: "docker.io", Repository: "library/nginx"}},
		{"nginx:1.27", Reference{Registry: "docker.io", Repository: "library/nginx", Tag: "1.27"}},
		{"example/app:v1", Reference{Registry: "docker.io", Repository: "example/app", Tag: "v1"}},
		{"myregistry.azurecr.io/team/app:v1@" + dg, Reference{Registry: "myregistry.azurecr.io", Repository: "team/app", Tag: "v1", Digest: dg}},
		{"localhost:5000/app", Reference{Registry: "localhost:5000", Repository: "app"}},
		{"localhost/app:x", Reference{Registry: "localhost", Repository: "app", Tag: "x"}},
		{"docker-pullable://Index.Docker.io/library/redis@" + dg, Reference{Registry: "docker.io", Repository: "library/redis", Digest: dg}},
		{"europe-west1-docker.pkg.dev/my-project/repo/img:1", Reference{Registry: "europe-west1-docker.pkg.dev", Repository: "my-project/repo/img", Tag: "1"}},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseReference(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %+v want %+v", got, tt.want)
			}
		})
	}
}

func TestParseReferenceErrors(t *testing.T) {
	for _, in := range []string{"", "UPPER/case", "app@sha256:short", "app:bad tag", "a//b", strings.Repeat("a", 5000)} {
		if _, err := ParseReference(in); err == nil {
			t.Errorf("%q: expected error", in)
		}
	}
}

func TestIndex(t *testing.T) {
	w1 := core.UsageRef{Cluster: "prod", Namespace: "a", Kind: "Deployment", Name: "web"}
	w2 := core.UsageRef{Cluster: "dev", Namespace: "a", Kind: "Pod", Name: "x"}
	s1 := Snapshot{Version: 1, Source: "prod", Complete: true, References: []Use{{Registry: "R.example.com", Repository: "app", Digest: "sha256:a", Workload: w1}}}
	s2 := Snapshot{
		Version: 1, Source: "dev", Complete: false,
		References: []Use{{Registry: "r.example.com", Repository: "app", Digest: "sha256:a", Workload: w2}, {Registry: "r.example.com", Repository: "app", Digest: "sha256:a", Workload: w2}},
		Unresolved: []Unresolved{{Registry: "r.example.com", Repository: "other", Tag: "latest", Workload: w2, Reason: "pod not started"}},
	}
	idx := NewIndex(s1, s2)
	got := idx.Uses("https://r.example.com/", "app", "sha256:a")
	if len(got) != 2 || got[0].Cluster != "dev" {
		t.Fatalf("uses sorted and deduplicated: %+v", got)
	}
	if len(idx.Uses("r.example.com", "app", "sha256:b")) != 0 {
		t.Fatal("unexpected use")
	}
	if len(idx.Unresolved("r.example.com", "other")) != 1 || len(idx.Unresolved("r.example.com", "app")) != 0 {
		t.Fatal("unresolved lookup wrong")
	}
	if inc := idx.Incomplete(); len(inc) != 1 || inc[0] != "dev" {
		t.Fatalf("incomplete: %v", inc)
	}
}

func TestDecode(t *testing.T) {
	ok := `{"version":1,"source":"c","collectedAt":"2026-12-17T00:00:00Z","complete":true,"references":[]}`
	if _, err := Decode(strings.NewReader(ok)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"version":2,"source":"c"}`, `{"version":1,"extra":true}`, `not json`} {
		if _, err := Decode(strings.NewReader(bad)); err == nil {
			t.Errorf("%s: expected error", bad)
		}
	}
}

func FuzzParseReference(f *testing.F) {
	for _, s := range []string{"nginx", "a/b:c@" + dg, "localhost:5000/x", "docker://x", ":", "@", "a:b:c"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		ref, err := ParseReference(s)
		if err != nil {
			return
		}
		if ref.Registry == "" || ref.Repository == "" {
			t.Fatalf("accepted %q with empty parts: %+v", s, ref)
		}
	})
}

// FuzzDecodeSnapshot: snapshots come from files and from OCI artifacts
// pushed by collectors in other clusters: decoding and indexing them never
// panics.
func FuzzDecodeSnapshot(f *testing.F) {
	f.Add([]byte(`{"version":1,"source":"prod","collectedAt":"2026-12-17T00:00:00Z","complete":true,"references":[{"registry":"r.example.com","repository":"app","digest":"sha256:` + strings.Repeat("a", 64) + `","workload":{"cluster":"c","namespace":"n","kind":"Deployment","name":"w","container":"x"}}]}`))
	f.Add([]byte(`{"version":1,"references":[{"registry":"","repository":"","digest":"","tag":"latest"}]}`))
	f.Add([]byte(`{"version":2}`))
	f.Add([]byte(`{"version":1,"unknown":1}`))
	f.Fuzz(func(_ *testing.T, b []byte) {
		s, err := Decode(bytes.NewReader(b))
		if err != nil {
			return
		}
		ix := NewIndex(s)
		for _, r := range s.References {
			_ = ix.Uses(r.Registry, r.Repository, r.Digest)
			_ = ix.Unresolved(r.Registry, r.Repository)
		}
		_ = ix.Incomplete()
	})
}
