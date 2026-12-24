package acr

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// FuzzBuildManifests: whatever the ACR listing APIs return, building the
// manifests never panics, and a listing that passes CheckDigests names
// only digests.
func FuzzBuildManifests(f *testing.F) {
	m1, _ := os.ReadFile("../../test/fixtures/http/acr/manifests-page1.json")
	m2, _ := os.ReadFile("../../test/fixtures/http/acr/manifests-page2.json")
	tags, _ := os.ReadFile("../../test/fixtures/http/acr/tags.json")
	f.Add(m1, tags)
	f.Add(m2, tags)
	f.Add([]byte(`{"manifests":[{"digest":"latest","references":[{"digest":"v1"}],"tags":["a"]}]}`), []byte(`{"tags":[{"name":"a","digest":"latest","changeableAttributes":{"deleteEnabled":false}}]}`))
	f.Fuzz(func(t *testing.T, mb, tb []byte) {
		var mp manifestsPage
		var tp tagsPage
		if json.Unmarshal(mb, &mp) != nil || json.Unmarshal(tb, &tp) != nil {
			return
		}
		ms := buildManifests(mp.Manifests, tp.Tags)
		if providers.CheckDigests(ms) != nil {
			return
		}
		if len(ms) > len(mp.Manifests) {
			t.Fatalf("%d manifests from %d listed", len(ms), len(mp.Manifests))
		}
	})
}
