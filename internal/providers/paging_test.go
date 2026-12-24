package providers

import (
	"net/url"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

func TestNextPage(t *testing.T) {
	cur, _ := url.Parse("https://reg.example.com/acr/v1/_catalog?n=2")
	tests := []struct {
		link, want string
		err        bool
	}{
		{"", "", false},
		{`</acr/v1/_catalog?last=b&n=2>; rel="next"`, "https://reg.example.com/acr/v1/_catalog?last=b&n=2", false},
		{`<https://reg.example.com/v2/x/tags/list?last=t>; rel=next`, "https://reg.example.com/v2/x/tags/list?last=t", false},
		{`</a>; rel="prev"`, "", false},
		{`<https://169.254.169.254/latest>; rel="next"`, "", true},
		{`<http://reg.example.com/acr/v1/_catalog>; rel="next"`, "", true},
		{`<//evil.example.com/x>; rel="next"`, "", true},
	}
	for _, tt := range tests {
		got, err := NextPage(cur, tt.link)
		if (err != nil) != tt.err {
			t.Fatalf("%q: err %v", tt.link, err)
		}
		if s := ""; got != nil {
			s = got.String()
			if s != tt.want {
				t.Fatalf("%q: got %s want %s", tt.link, s, tt.want)
			}
		} else if tt.want != "" {
			t.Fatalf("%q: no next page", tt.link)
		}
	}
}

func TestMarkSignatureTags(t *testing.T) {
	sig := "sha256-" + strings.Repeat("a", 64)
	ms := []core.Manifest{
		{Digest: "a", Tags: []core.Tag{{Name: sig + ".sig"}}},
		{Digest: "b", Tags: []core.Tag{{Name: sig + ".att"}, {Name: sig + ".sbom"}}},
		{Digest: "c", Tags: []core.Tag{{Name: sig + ".sig"}, {Name: "v1"}}},
		{Digest: "d"},
		{Digest: "e", ArtifactType: "x", Tags: []core.Tag{{Name: sig + ".sig"}}},
		{Digest: "f", Tags: []core.Tag{{Name: "sha256-abc.sig"}}},
	}
	MarkSignatureTags(ms)
	want := []string{SignatureTagArtifactType, SignatureTagArtifactType, "", "", "x", ""}
	for i, m := range ms {
		if m.ArtifactType != want[i] {
			t.Errorf("%s: %q", m.Digest, m.ArtifactType)
		}
	}
}

// FuzzSameOrigin: whatever a provider puts in its "next page" field, the
// next request never leaves the origin of the current one (credentials).
func FuzzSameOrigin(f *testing.F) {
	for _, s := range []string{
		"", "/v2/x?page=2", "https://api.example.com/v2/x?page=2", "https://evil.example.com/x",
		"//evil.example.com/x", "http://api.example.com/x", "https://api.example.com:444/x",
		"https://api.example.com@evil.example.com/", "\\\\evil.example.com", "%2F%2Fevil", "page=2",
	} {
		f.Add(s)
	}
	cur, _ := url.Parse("https://api.example.com/v2/repositories?page=1")
	f.Fuzz(func(t *testing.T, next string) {
		u, err := SameOrigin(cur, next)
		if err == nil && u != nil && (u.Scheme != cur.Scheme || u.Host != cur.Host) {
			t.Fatalf("next %q left the origin: %s", next, u)
		}
		u, err = NextPage(cur, "<"+next+`>; rel="next"`)
		if err == nil && u != nil && (u.Scheme != cur.Scheme || u.Host != cur.Host) {
			t.Fatalf("Link %q left the origin: %s", next, u)
		}
	})
}
