//go:build integration

package integration

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/test/integration/seed"
)

const (
	sigType  = "application/vnd.dev.cosign.artifact.sig.v1+json"
	sbomType = "application/spdx+json"
)

// listed returns the repository's manifests as the oci provider lists them
// (referrers discovery on), by digest.
func listed(t *testing.T, repo string) map[core.Digest]core.Manifest {
	t.Helper()
	a, err := oci.New(oci.Options{Endpoint: endpoint, PlainHTTP: true, DiscoverReferrers: true})
	if err != nil {
		t.Fatal(err)
	}
	ms, err := a.ListManifests(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	out := map[core.Digest]core.Manifest{}
	for _, m := range ms {
		out[m.Digest] = m
	}
	return out
}

// TestReferrersFollowTheirSubject (ADR 0048), against a real registry:
// untagged signatures and SBOMs are listed with their subject; with
// orphanReferrers, those of an image the plan deletes go after it, and
// those of a kept image stay.
func TestReferrersFollowTheirSubject(t *testing.T) {
	ctx := context.Background()
	repo := repoName(t, "signed")
	p := seed.Pusher{Endpoint: endpoint}
	pushed := must[ocispec.Descriptor](t)
	old := pushed(p.Image(ctx, repo, daysAgo(90), amd64, "old-signed", "v1"))
	kept := pushed(p.Image(ctx, repo, daysAgo(2), amd64, "new-signed", "v2"))
	d := map[string]core.Digest{
		"old":      core.Digest(old.Digest),
		"kept":     core.Digest(kept.Digest),
		"old-sig":  core.Digest(pushed(p.ReferrerAt(ctx, repo, old, sigType, daysAgo(90))).Digest),
		"kept-sig": core.Digest(pushed(p.ReferrerAt(ctx, repo, kept, sigType, daysAgo(90))).Digest),
	}
	sbom := pushed(p.ReferrerAt(ctx, repo, old, sbomType, daysAgo(90)))
	d["sbom"] = core.Digest(sbom.Digest)
	d["sbom-sig"] = core.Digest(pushed(p.ReferrerAt(ctx, repo, sbom, sigType, daysAgo(90))).Digest)

	ms := listed(t, repo)
	for name, subject := range map[string]string{"old-sig": "old", "kept-sig": "kept", "sbom": "old", "sbom-sig": "sbom"} {
		if m, ok := ms[d[name]]; !ok || m.Subject != d[subject] {
			t.Fatalf("%s listed with subject %s: %+v (listed %d)", name, subject, m, len(ms))
		}
	}

	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfg, fmt.Appendf(nil, `version: 1
provider: oci
defaults:
  dryRun: false
  safeguards: {minKeep: 0, minAge: 1d, maxDeletePercent: 100}
registries:
  - name: local
    endpoint: %s
    authRef: {authType: anonymous, allowDiscouragedAuth: {reason: integration tests}}
    transport: {plainHTTP: {reason: local registry without TLS}}
    discovery: {repositories: [%s]}
    acknowledgeUnmonitoredClusters: {reason: integration tests}
    rules:
      - id: old
        delete: {olderThanDays: 30}
      - id: orphans
        delete: {orphanReferrers: true}
`, endpoint, repo), 0o600); err != nil {
		t.Fatal(err)
	}
	e := newApplyEnv(t)
	out, stderr, code := e.run(t, "apply", "--config", cfg, "--apply")
	if r := decodeReport(t, out); code != cli.ExitOK || r.Registries[0].Status != apply.StatusApplied {
		t.Fatalf("apply: exit %d %+v\n%s", code, r.Registries, stderr)
	}
	ms = listed(t, repo)
	for name, want := range map[string]bool{"old": false, "old-sig": false, "sbom": false, "sbom-sig": false, "kept": true, "kept-sig": true} {
		if _, ok := ms[d[name]]; ok != want {
			t.Errorf("%s present=%v, want %v", name, ok, want)
		}
	}
}
