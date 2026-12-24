package gar

import (
	"encoding/json"
	"strings"
	"testing"

	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// FuzzRecords: Artifact Registry versions are digests or the listing fails;
// sizes may come as numbers or strings.
func FuzzRecords(f *testing.F) {
	d := "sha256:" + strings.Repeat("a", 64)
	f.Add([]byte(`[{"name":"projects/p/locations/l/repositories/r/packages/app/versions/`+d+`","createTime":"2026-12-01T00:00:00Z","metadata":{"imageSizeBytes":"1024"}}]`), d, "v1")
	f.Add([]byte(`[{"name":"projects/p/locations/l/repositories/r/packages/app/versions/latest","metadata":{"imageSizeBytes":12}}]`), "latest", "x")
	f.Add([]byte(`[{"name":"x/versions/sha256%3A`+strings.Repeat("b", 64)+`","metadata":{"imageSizeBytes":-1}}]`), d, "")
	f.Fuzz(func(t *testing.T, b []byte, tagged, tag string) {
		var vs []version
		if json.Unmarshal(b, &vs) != nil {
			return
		}
		recs, roots, err := records(vs, map[core.Digest][]string{core.Digest(tagged): {tag}})
		if err != nil {
			return
		}
		for i, r := range recs {
			if godigest.Digest(r.Digest).Validate() != nil || roots[i] != r.Digest {
				t.Fatalf("accepted %q (root %q)", r.Digest, roots[i])
			}
		}
	})
}
