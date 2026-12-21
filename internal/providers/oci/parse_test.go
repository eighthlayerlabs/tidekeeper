package oci

import (
	"strings"
	"testing"
	"time"

	digest "github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
)

func TestBuildTime(t *testing.T) {
	tests := map[string]time.Time{
		"":                               {},
		"not a date":                     {},
		"1970-01-01T00:00:00Z":           {}, // reproducible builds: unknown
		"0001-01-01T00:00:00Z":           {},
		"2026-12-01T10:00:00.5+01:00":    time.Date(2026, 12, 1, 9, 0, 0, 5e8, time.UTC),
		"2026-12-01T10:00:00Z":           time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		"2026-12-01T10:00:00.123456789Z": time.Date(2026, 12, 1, 10, 0, 0, 123456789, time.UTC),
	}
	for in, want := range tests {
		if got := buildTime(in); !got.Equal(want) {
			t.Errorf("%q: got %v want %v", in, got, want)
		}
	}
}

func TestParseManifestArtifactTypes(t *testing.T) {
	d := ocispec.Descriptor{Digest: digest.Digest("sha256:" + strings.Repeat("1", 64)), MediaType: mtImage}
	tests := []struct {
		name, body, wantArtifact string
		readsConfig              bool
	}{
		{"image", `{"config":{"mediaType":"application/vnd.oci.image.config.v1+json","size":2},"layers":[{"size":3}]}`, "", true},
		{"docker image", `{"config":{"mediaType":"application/vnd.docker.container.image.v1+json","size":2}}`, "", true},
		{"helm chart", `{"config":{"mediaType":"application/vnd.cncf.helm.config.v1+json","size":2}}`, "application/vnd.cncf.helm.config.v1+json", false},
		{"artifact", `{"artifactType":"application/spdx+json","config":{"mediaType":"application/vnd.oci.empty.v1+json","size":2}}`, "application/spdx+json", false},
		{"config without media type", `{"config":{}}`, unknownArtifactType, false}, // fuzz finding
	}
	for _, tt := range tests {
		p, err := parseManifest(d, []byte(tt.body))
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if p.m.ArtifactType != tt.wantArtifact || (p.config != nil) != tt.readsConfig {
			t.Errorf("%s: artifactType %q config %v", tt.name, p.m.ArtifactType, p.config != nil)
		}
	}
	if p, _ := parseManifest(d, []byte(`{"config":{"mediaType":"application/vnd.oci.image.config.v1+json","size":2},"layers":[{"size":3},{"size":5}]}`)); p.m.SizeBytes != 10 {
		t.Fatalf("size %d", p.m.SizeBytes)
	}
}

func TestParseManifestSubjectAndErrors(t *testing.T) {
	d := ocispec.Descriptor{Digest: digest.Digest("sha256:" + strings.Repeat("1", 64))}
	sub := "sha256:" + strings.Repeat("2", 64)
	p, err := parseManifest(d, []byte(`{"mediaType":"application/vnd.oci.image.manifest.v1+json","artifactType":"x","config":{"mediaType":"application/vnd.oci.empty.v1+json"},"subject":{"digest":"`+sub+`"}}`))
	if err != nil || string(p.m.Subject) != sub || p.m.MediaType != mtImage {
		t.Fatalf("%+v %v", p.m, err)
	}
	for _, bad := range []string{`not json`, `{}`} {
		if _, err := parseManifest(d, []byte(bad)); err == nil {
			t.Fatalf("%s must fail", bad)
		}
	}
}

func TestApplyConfigKeepsAnnotationDate(t *testing.T) {
	d := ocispec.Descriptor{Digest: digest.Digest("sha256:" + strings.Repeat("1", 64)), MediaType: mtImage}
	p, _ := parseManifest(d, []byte(`{"annotations":{"org.opencontainers.image.created":"2026-01-01T00:00:00Z"},"config":{"mediaType":"application/vnd.oci.image.config.v1+json"}}`))
	if err := applyConfig(&p.m, []byte(`{"created":"2020-05-05T00:00:00Z","os":"linux","architecture":"arm64","variant":"v8"}`)); err != nil {
		t.Fatal(err)
	}
	if p.m.Created.Year() != 2026 || p.m.Platform != "linux/arm64/v8" {
		t.Fatalf("%+v", p.m)
	}
	if err := applyConfig(&p.m, []byte(`{`)); err == nil {
		t.Fatal("invalid config must fail")
	}
}

func TestIsReferrersTag(t *testing.T) {
	for tag, want := range map[string]bool{
		"sha256-" + strings.Repeat("a", 64):  true,
		"sha512-" + strings.Repeat("b", 128): true,
		"sha256-" + strings.Repeat("A", 64):  false,
		"sha256-abc":                         false,
		"v1.0":                               false,
	} {
		if isReferrersTag(tag) != want {
			t.Errorf("%s", tag)
		}
	}
}

func FuzzParseManifest(f *testing.F) {
	f.Add([]byte(`{"config":{"mediaType":"application/vnd.oci.image.config.v1+json","size":2},"layers":[{"size":3}]}`))
	f.Add([]byte(`{"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"digest":"sha256:00","size":1}]}`))
	d := ocispec.Descriptor{Digest: digest.Digest("sha256:" + strings.Repeat("1", 64))}
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := parseManifest(d, b)
		if err == nil && p.config == nil && p.children == nil && p.m.ArtifactType == "" && !isIndexType(p.m.MediaType) && p.m.MediaType == "" {
			// A manifest with a non-image config must carry an artifact type.
			t.Fatalf("image without config parsed: %+v", p.m)
		}
	})
}
