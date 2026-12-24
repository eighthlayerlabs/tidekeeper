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

	got = decisions(DecideRepository(base(t, ms, Settings{Rules: rules(t, old, orphans)})))
	if got[sig.Digest] != core.DecisionProtected {
		t.Errorf("the age rule never reaches referrers, even next to orphanReferrers: %v", got[sig.Digest])
	}
}

func TestOrphanReferrersOnlyInDelete(t *testing.T) {
	_, err := policy.Compile([]policy.RuleSpec{{ID: "k", Keep: &policy.SelectorSpec{OrphanReferrers: true}}}, "rules")
	if err == nil || !strings.Contains(err.Error(), "only valid inside delete") {
		t.Errorf("keep orphanReferrers: %v", err)
	}
}
