package decision

import (
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
)

// TestOrphanReferrers (ADR 0047): referrers whose subject is gone are
// deleted by orphanReferrers rules only; other rules never reach them.
func TestOrphanReferrers(t *testing.T) {
	sha := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	live := img(sha("a"), 100, "v1")
	sig := img(sha("b"), 100) // OCI referrer of live
	sig.Subject, sig.ArtifactType = live.Digest, "application/vnd.dev.cosign.artifact.sig.v1+json"
	orphan := img(sha("c"), 100) // OCI referrer of a deleted image
	orphan.Subject, orphan.ArtifactType = core.Digest(sha("9")), "application/spdx+json"
	tagSig := img(sha("d"), 100, "sha256-"+strings.Repeat("8", 64)+".sig") // cosign tag scheme, subject gone
	tagSig.ArtifactType = "application/vnd.tidekeeper.cosign-tag-scheme"
	ms := []core.Manifest{live, sig, orphan, tagSig}
	old := policy.RuleSpec{ID: "old", Delete: &policy.SelectorSpec{OlderThanDays: new(int)}}
	*old.Delete.OlderThanDays = 30
	orphans := policy.RuleSpec{ID: "orphans", Delete: &policy.SelectorSpec{OrphanReferrers: true}}

	got := decisions(DecideRepository(base(t, ms, Settings{Rules: rules(t, old)})))
	if got[live.Digest] != core.DecisionDelete {
		t.Errorf("the old image is deleted: %v", got[live.Digest])
	}
	for _, d := range []core.Digest{sig.Digest, orphan.Digest, tagSig.Digest} {
		if got[d] != core.DecisionProtected {
			t.Errorf("without orphanReferrers, %s stays protected: %v", d, got[d])
		}
	}

	got = decisions(DecideRepository(base(t, ms, Settings{Rules: rules(t, orphans)})))
	if got[orphan.Digest] != core.DecisionDelete || got[tagSig.Digest] != core.DecisionDelete {
		t.Errorf("orphaned referrers are deleted: %v %v", got[orphan.Digest], got[tagSig.Digest])
	}
	if got[sig.Digest] != core.DecisionProtected || got[live.Digest] == core.DecisionDelete {
		t.Errorf("a referrer of a live image stays, and images are untouched: %v %v", got[sig.Digest], got[live.Digest])
	}

	// The age rule deletes live; its signature goes with it, through the
	// orphanReferrers rule (ADR 0048), never through the age rule.
	plan := DecideRepository(base(t, ms, Settings{Rules: rules(t, old, orphans)}))
	for _, it := range plan.Items {
		if it.Digest == sig.Digest && (it.Decision != core.DecisionDelete || it.Reason.Ref != "orphans" || it.Subject != live.Digest) {
			t.Errorf("a referrer of a deleted image is deleted by orphanReferrers: %+v", it)
		}
	}
}

// TestKeptSubjectProtectsReferrers (ADR 0048): a referrer whose subject
// stays is never deleted, whatever selected it.
func TestKeptSubjectProtectsReferrers(t *testing.T) {
	sha := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	const sigType = "application/vnd.dev.cosign.artifact.sig.v1+json"
	live := img(sha("a"), 100, "v1")
	sig := img(sha("b"), 100)
	sig.Subject, sig.ArtifactType = live.Digest, sigType
	ms := []core.Manifest{live, sig}
	old := policy.RuleSpec{ID: "old", Delete: &policy.SelectorSpec{OlderThanDays: new(int)}}
	*old.Delete.OlderThanDays = 30
	orphans := policy.RuleSpec{ID: "orphans", Delete: &policy.SelectorSpec{OrphanReferrers: true}}

	// Signatures in scope and an age rule, but v1 is protected: its
	// signature stays.
	got := decisions(DecideRepository(base(t, ms, Settings{Rules: rules(t, old), ArtifactTypes: []string{sigType}, ProtectedTags: []string{"v1"}})))
	if got[live.Digest] == core.DecisionDelete || got[sig.Digest] != core.DecisionProtected {
		t.Errorf("a kept image keeps its signature: %v %v", got[live.Digest], got[sig.Digest])
	}
	// The rules delete v1 but a protection keeps it: the cascade is undone.
	got = decisions(DecideRepository(base(t, ms, Settings{Rules: rules(t, old, orphans), ProtectedTags: []string{"v1"}})))
	if got[sig.Digest] != core.DecisionProtected {
		t.Errorf("no cascade from a protected image: %v", got[sig.Digest])
	}
}

func TestOrphanReferrersOnlyInDelete(t *testing.T) {
	_, err := policy.Compile([]policy.RuleSpec{{ID: "k", Keep: &policy.SelectorSpec{OrphanReferrers: true}}}, "rules")
	if err == nil || !strings.Contains(err.Error(), "only valid inside delete") {
		t.Errorf("keep orphanReferrers: %v", err)
	}
}

// TestCascadeReachesInScopeReferrersAndChains (ADR 0048): referrers listed
// in artifactTypes cascade too, and so does a referrer of a referrer.
func TestCascadeReachesInScopeReferrersAndChains(t *testing.T) {
	sha := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	const sbomType, sigType = "application/spdx+json", "application/vnd.dev.cosign.artifact.sig.v1+json"
	image := img(sha("a"), 100, "v1")
	sbom := img(sha("b"), 1) // too young for the age rule: only the cascade deletes it
	sbom.Subject, sbom.ArtifactType = image.Digest, sbomType
	sbomSig := img(sha("c"), 1) // signature of the SBOM
	sbomSig.Subject, sbomSig.ArtifactType = sbom.Digest, sigType
	ms := []core.Manifest{image, sbom, sbomSig}
	old := policy.RuleSpec{ID: "old", Delete: &policy.SelectorSpec{OlderThanDays: new(int)}}
	*old.Delete.OlderThanDays = 30
	orphans := policy.RuleSpec{ID: "orphans", Delete: &policy.SelectorSpec{OrphanReferrers: true}}

	// SBOMs are in scope (every rule sees them); signatures are not.
	plan := DecideRepository(base(t, ms, Settings{Rules: rules(t, old, orphans), ArtifactTypes: []string{sbomType}}))
	got := map[core.Digest]Item{}
	for _, it := range plan.Items {
		got[it.Digest] = it
	}
	for _, d := range []core.Digest{image.Digest, sbom.Digest, sbomSig.Digest} {
		if got[d].Decision != core.DecisionDelete {
			t.Errorf("%s: want delete, got %s (%+v)", d, got[d].Decision, got[d].Reason)
		}
	}
	if got[sbom.Digest].Reason.Ref != "orphans" {
		t.Errorf("the SBOM goes through orphanReferrers, not the age rule: %+v", got[sbom.Digest].Reason)
	}
	if !strings.Contains(got[sbomSig.Digest].Reason.Message, "deleted by this plan") {
		t.Errorf("the reason says the subject goes in this plan: %+v", got[sbomSig.Digest].Reason)
	}
	// Without orphanReferrers nothing cascades: the young SBOM stays.
	plan = DecideRepository(base(t, ms, Settings{Rules: rules(t, old), ArtifactTypes: []string{sbomType}}))
	for _, it := range plan.Items {
		if it.Digest != image.Digest && it.Decision == core.DecisionDelete {
			t.Errorf("no cascade without orphanReferrers: %s %s", it.Digest, it.Decision)
		}
	}
}
