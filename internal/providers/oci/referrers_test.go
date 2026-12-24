package oci

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/ocitest"
)

const (
	sigType  = "application/vnd.dev.cosign.artifact.sig.v1+json"
	sbomType = "application/spdx+json"
)

func referrersAdapter(t *testing.T, srv *httptest.Server, discover bool) *Adapter {
	t.Helper()
	a, err := New(Options{
		Endpoint: strings.TrimPrefix(srv.URL, "http://"), PlainHTTP: true,
		BlockedRealmPrefixes: []netip.Prefix{}, DiscoverReferrers: discover,
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// TestDiscoverReferrersThroughTheAPI (ADR 0048): referrers without a tag,
// and referrers of referrers, are listed with their subject.
func TestDiscoverReferrersThroughTheAPI(t *testing.T) {
	reg := ocitest.New()
	reg.ReferrersAPI = true
	img, _ := reg.Image("app", "v1", ocitest.Platform{OS: "linux", Arch: "amd64"}, "v1")
	sbom, _ := reg.Referrer("app", img, sbomType, "sbom", map[string]string{"org.opencontainers.image.created": "2026-12-01T00:00:00Z"})
	sbomSig, _ := reg.Referrer("app", sbom, sigType, "sbom-sig", nil)
	srv := httptest.NewServer(reg)
	defer srv.Close()

	ms, err := referrersAdapter(t, srv, true).ListManifests(t.Context(), "app")
	if err != nil {
		t.Fatal(err)
	}
	got := byDigest(ms)
	if m := got[core.Digest(sbom)]; m.Subject != core.Digest(img) || m.ArtifactType != sbomType || m.Created.IsZero() {
		t.Errorf("SBOM: %+v", m)
	}
	if m := got[core.Digest(sbomSig)]; m.Subject != core.Digest(sbom) {
		t.Errorf("signature of the SBOM: %+v", m)
	}

	// Off by default: adapters whose provider API lists everything.
	ms, err = referrersAdapter(t, srv, false).ListManifests(t.Context(), "app")
	if err != nil || len(ms) != 1 {
		t.Errorf("without discovery only the tagged image: %d %v", len(ms), err)
	}
}

// TestDiscoverReferrersThroughTheTagSchema: without the referrers API, the
// referrers tag schema (an index tagged sha256-<hex>) is read instead.
func TestDiscoverReferrersThroughTheTagSchema(t *testing.T) {
	reg := ocitest.New()
	img, _ := reg.Image("app", "v1", ocitest.Platform{OS: "linux", Arch: "amd64"}, "v1")
	sig, n := reg.Referrer("app", img, sigType, "sig", nil)
	reg.Manifest("app", "application/vnd.oci.image.index.v1+json", map[string]any{
		"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json",
		"manifests": []any{map[string]any{"mediaType": "application/vnd.oci.image.manifest.v1+json", "digest": sig, "size": n, "artifactType": sigType}},
	}, strings.Replace(img, ":", "-", 1))
	srv := httptest.NewServer(reg)
	defer srv.Close()

	ms, err := referrersAdapter(t, srv, true).ListManifests(t.Context(), "app")
	if err != nil {
		t.Fatal(err)
	}
	got := byDigest(ms)
	if m := got[core.Digest(sig)]; m.Subject != core.Digest(img) {
		t.Errorf("signature found through the tag schema: %+v", ms)
	}
	if len(ms) != 2 {
		t.Errorf("the tag-schema index itself is never listed: %d manifests", len(ms))
	}
}

// TestDiscoveryFailureIsNotFatal: a registry that fails the referrers
// call still lists everything else (an unlisted referrer is never deleted).
func TestDiscoveryFailureIsNotFatal(t *testing.T) {
	reg := ocitest.New()
	img, _ := reg.Image("app", "v1", ocitest.Platform{OS: "linux", Arch: "amd64"}, "v1")
	reg.Referrer("app", img, sigType, "sig", nil)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/referrers/") {
			http.Error(w, "boom", http.StatusBadRequest) // any error but 404
			return
		}
		reg.ServeHTTP(w, r)
	}))
	defer srv.Close()

	ms, err := referrersAdapter(t, srv, true).ListManifests(t.Context(), "app")
	if err != nil || len(ms) != 1 {
		t.Errorf("listing survives a failed discovery: %d %v", len(ms), err)
	}
}

// TestReferrersByAPINeverGetsManifests: the descriptor-only mode used for
// Docker Hub, where a manifest GET counts as a pull.
func TestReferrersByAPINeverGetsManifests(t *testing.T) {
	reg := ocitest.New()
	reg.ReferrersAPI = true
	img, _ := reg.Image("app", "v1", ocitest.Platform{OS: "linux", Arch: "amd64"}, "v1")
	sig, _ := reg.Referrer("app", img, sigType, "sig", map[string]string{"org.opencontainers.image.created": "2026-12-01T00:00:00Z"})
	sigSig, _ := reg.Referrer("app", sig, sigType, "sig-sig", nil)
	srv := httptest.NewServer(reg)
	defer srv.Close()
	a := referrersAdapter(t, srv, false)

	ms, err := a.ReferrersByAPI(t.Context(), "app", []core.Digest{core.Digest(img)})
	if err != nil {
		t.Fatal(err)
	}
	got := byDigest(ms)
	if m := got[core.Digest(sig)]; m.Subject != core.Digest(img) || m.ArtifactType != sigType || m.Created.IsZero() {
		t.Errorf("signature from its descriptor: %+v", m)
	}
	if m := got[core.Digest(sigSig)]; m.Subject != core.Digest(sig) || !m.Created.IsZero() {
		t.Errorf("no created annotation: unknown date: %+v", m)
	}
	if len(reg.ManifestGets) != 0 {
		t.Errorf("no manifest GET (a pull on Docker Hub): %v", reg.ManifestGets)
	}

	reg.ReferrersAPI = false
	if _, err := a.ReferrersByAPI(t.Context(), "app", []core.Digest{core.Digest(img)}); !errors.Is(err, ErrReferrersAPIUnsupported) {
		t.Errorf("no API, no tag-schema fallback: %v", err)
	}
	if len(reg.ManifestGets) != 0 {
		t.Errorf("no fallback GET: %v", reg.ManifestGets)
	}
}
