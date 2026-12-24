package oci

import (
	"encoding/json"
	"strings"
	"testing"

	godigest "github.com/opencontainers/go-digest"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// FuzzReferrerFrom: a referrers API descriptor becomes a referrer only
// with a valid digest, and always keeps the subject it was asked for.
func FuzzReferrerFrom(f *testing.F) {
	d := "sha256:" + strings.Repeat("c", 64)
	f.Add([]byte(`{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"` + d + `","size":512,"artifactType":"application/spdx+json","annotations":{"org.opencontainers.image.created":"2026-12-01T00:00:00Z"}}`))
	f.Add([]byte(`{"digest":"latest","size":-1}`))
	f.Add([]byte(`{"digest":"` + d + `","annotations":{"org.opencontainers.image.created":"1970-01-01T00:00:00Z"}}`))
	subject := core.Digest("sha256:" + strings.Repeat("a", 64))
	f.Fuzz(func(t *testing.T, b []byte) {
		var desc ocispec.Descriptor
		if json.Unmarshal(b, &desc) != nil {
			return
		}
		m, ok := referrerFrom(desc, subject)
		if !ok {
			return
		}
		if godigest.Digest(m.Digest).Validate() != nil || m.Subject != subject {
			t.Fatalf("accepted %+v", m)
		}
		if !m.Created.IsZero() && m.Created.Unix() <= 0 {
			t.Fatalf("epoch date kept: %s", m.Created)
		}
	})
}
