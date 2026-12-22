package decision

import (
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

var now = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)

const reg = "registry.example.com"

func img(d string, daysAgo int, tags ...string) core.Manifest {
	ts := now.Add(-time.Duration(daysAgo) * 24 * time.Hour)
	m := core.Manifest{Digest: core.Digest(d), Created: ts, Updated: ts, SizeBytes: 100}
	for _, t := range tags {
		m.Tags = append(m.Tags, core.Tag{Name: t, Created: ts, Updated: ts})
	}
	return m
}

func rules(t *testing.T, specs ...policy.RuleSpec) []policy.Rule {
	t.Helper()
	r, err := policy.Compile(specs, "rules")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var deleteAll = policy.RuleSpec{Delete: &policy.SelectorSpec{All: true}}

func inUse(digests ...string) *usage.Index {
	s := usage.Snapshot{Version: 1, Source: "prod", Complete: true}
	for _, d := range digests {
		s.References = append(s.References, usage.Use{
			Registry: reg, Repository: "app", Digest: core.Digest(d),
			Workload: core.UsageRef{Cluster: "prod", Namespace: "web", Kind: "Deployment", Name: "app"},
		})
	}
	return usage.NewIndex(s)
}

func decisions(p RepoPlan) map[core.Digest]core.Decision {
	out := map[core.Digest]core.Decision{}
	for _, it := range p.Items {
		out[it.Digest] = it.Decision
	}
	return out
}

// base builds an input. Tests that do not exercise safeguards get them
// disabled explicitly: the zero value (0% deletable) is deliberately strict.
func base(t *testing.T, ms []core.Manifest, s Settings) Input {
	t.Helper()
	if s.Safeguards == (Safeguards{}) {
		s.Safeguards.MaxDeletePercent = 100
	}
	return Input{Registry: reg, Repository: "app", Manifests: ms, Settings: s, Now: now}
}

func TestInUseIsBlockedWithReason(t *testing.T) {
	in := base(t, []core.Manifest{img("a", 40, "v1"), img("b", 40, "v2")}, Settings{Rules: rules(t, deleteAll), ProtectInUse: true})
	in.Usage = inUse("a")
	p := DecideRepository(in)
	if d := decisions(p); d["a"] != core.DecisionBlockedInUse || d["b"] != core.DecisionDelete {
		t.Fatalf("got %v", d)
	}
	if p.Items[0].Reason.Ref != "in-use" || len(p.Items[0].Usage) != 1 || p.Items[0].Usage[0].Name != "app" {
		t.Fatalf("usage must be reported: %+v", p.Items[0])
	}
}

func TestProtectInUseDisabledAllowsDeletion(t *testing.T) {
	in := base(t, []core.Manifest{img("a", 40, "v1")}, Settings{Rules: rules(t, deleteAll), ProtectInUse: false})
	in.Usage = inUse("a")
	if d := decisions(DecideRepository(in)); d["a"] != core.DecisionDelete {
		t.Fatalf("got %v", d)
	}
}

func TestUnresolvedOrIncompleteUsageFailsClosed(t *testing.T) {
	unresolved := usage.NewIndex(usage.Snapshot{
		Version: 1, Source: "prod", Complete: true,
		Unresolved: []usage.Unresolved{{Registry: reg, Repository: "app", Tag: "latest", Reason: "pod pending"}},
	})
	incomplete := usage.NewIndex(usage.Snapshot{Version: 1, Source: "dev", Complete: false})
	for name, idx := range map[string]*usage.Index{"unresolved": unresolved, "incomplete": incomplete} {
		t.Run(name, func(t *testing.T) {
			in := base(t, []core.Manifest{img("a", 40, "v1")}, Settings{Rules: rules(t, deleteAll), ProtectInUse: true})
			in.Usage = idx
			if d := decisions(DecideRepository(in)); d["a"] != core.DecisionUnknownUsage {
				t.Fatalf("got %v", d)
			}
		})
	}
}

func TestProtections(t *testing.T) {
	locked := img("locked", 40, "x")
	locked.Immutable = true
	chart := img("chart", 40, "c1")
	chart.ArtifactType = "application/vnd.cncf.helm.config.v1+json"
	ms := []core.Manifest{img("self", 40, "tk"), locked, img("ref", 40, "base"), img("prod", 40, "prod-1"), img("plain", 40, "dev-1"), chart}
	s := Settings{
		Rules: rules(t, deleteAll), ProtectInUse: true, SelfDigests: []core.Digest{"self"},
		ProtectedReferences: []string{"base"}, ProtectedTags: []string{"prod-*"},
	}
	p := DecideRepository(base(t, ms, s))
	want := map[core.Digest]string{"self": "self", "locked": "immutable", "ref": "protectedReferences", "prod": "protectedTags", "chart": "artifactType"}
	for _, it := range p.Items {
		if ref, ok := want[it.Digest]; ok && (it.Decision != core.DecisionProtected || it.Reason.Ref != ref) {
			t.Errorf("%s: got %s/%s want protected/%s", it.Digest, it.Decision, it.Reason.Ref, ref)
		}
	}
	if decisions(p)["plain"] != core.DecisionDelete {
		t.Fatal("plain should be deleted")
	}
}

func TestArtifactTypeOptIn(t *testing.T) {
	chart := img("chart", 40, "c1")
	chart.ArtifactType = "application/vnd.cncf.helm.config.v1+json"
	s := Settings{Rules: rules(t, deleteAll), ArtifactTypes: []string{chart.ArtifactType}}
	if d := decisions(DecideRepository(base(t, []core.Manifest{chart}, s))); d["chart"] != core.DecisionDelete {
		t.Fatalf("got %v", d)
	}
}

func TestUsageSnapshotsAreNeverInScope(t *testing.T) {
	snap := img("snap", 400, "prod-eu")
	snap.ArtifactType = core.UsageSnapshotArtifactType
	s := Settings{Rules: rules(t, deleteAll), ArtifactTypes: []string{core.UsageSnapshotArtifactType}}
	if d := decisions(DecideRepository(base(t, []core.Manifest{snap}, s))); d["snap"] == core.DecisionDelete {
		t.Fatalf("usage snapshots must never be deleted, even when opted in: %v", d)
	}
}

func TestProtectedTagsAreDroppedFromUntag(t *testing.T) {
	m := img("a", 40, "prod-1", "feature-x", "feature-y")
	s := Settings{Rules: rules(t, policy.RuleSpec{Delete: &policy.SelectorSpec{TagRegex: "^(prod|feature)"}}), UntagSurplusTags: true, ProtectedTags: []string{"prod-*"}}
	// All tags match, so the rule votes a full delete; protectedTags stops it.
	if d := decisions(DecideRepository(base(t, []core.Manifest{m}, s))); d["a"] != core.DecisionProtected {
		t.Fatalf("got %v", d)
	}
	s.Rules = rules(t, policy.RuleSpec{Delete: &policy.SelectorSpec{TagRegex: "^(prod|feature-x)"}})
	p := DecideRepository(base(t, []core.Manifest{m}, s))
	if p.Items[0].Decision != core.DecisionUntag || len(p.Items[0].UntagTags) != 1 || p.Items[0].UntagTags[0] != "feature-x" {
		t.Fatalf("got %+v", p.Items[0])
	}
}

func TestIndexChildrenOfKeptIndexAreProtected(t *testing.T) {
	idx := img("index", 1, "v1")
	idx.Children = []core.Digest{"amd64", "arm64"}
	ms := []core.Manifest{idx, img("amd64", 1), img("arm64", 1), img("orphan", 1)}
	s := Settings{Rules: rules(t, policy.RuleSpec{Delete: &policy.SelectorSpec{Untagged: true}})}
	d := decisions(DecideRepository(base(t, ms, s)))
	if d["amd64"] != core.DecisionProtected || d["arm64"] != core.DecisionProtected || d["orphan"] != core.DecisionDelete || d["index"] != core.DecisionKeep {
		t.Fatalf("got %v", d)
	}
}

func TestSafeguards(t *testing.T) {
	ms := []core.Manifest{img("a", 1, "a"), img("b", 10, "b"), img("c", 20, "c"), img("d", 30, "d"), img("e", 40, "e")}
	tests := []struct {
		name    string
		g       Safeguards
		want    string // decision letter per manifest a..e: d=delete s=skipped b=blocked-in-use
		blocked bool
	}{
		{"none", Safeguards{MaxDeletePercent: 100}, "ddddd", false},
		{"zero value deletes nothing", Safeguards{MinKeep: 0, MaxDeletePercent: 0, MinAge: time.Nanosecond}, "sssss", true},
		{"minAge", Safeguards{MinAge: 15 * 24 * time.Hour, MaxDeletePercent: 100}, "ssddd", false},
		{"minKeep", Safeguards{MinKeep: 2, MaxDeletePercent: 100}, "ssddd", false},
		{"maxPercent blocks", Safeguards{MaxDeletePercent: 50}, "sssss", true},
		{"maxPercent ok", Safeguards{MinKeep: 3, MaxDeletePercent: 50}, "sssdd", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := DecideRepository(base(t, ms, Settings{Rules: rules(t, deleteAll), Safeguards: tt.g}))
			if got := letters(p); got != tt.want || (p.Blocked != nil) != tt.blocked {
				t.Fatalf("got %s blocked=%v, want %s blocked=%v", got, p.Blocked != nil, tt.want, tt.blocked)
			}
		})
	}
}

func TestMinAgeSkipsUnknownCreationTime(t *testing.T) {
	undated := core.Manifest{Digest: "u", Tags: []core.Tag{{Name: "x"}}}
	g := Safeguards{MinAge: 24 * time.Hour, MaxDeletePercent: 100}
	p := DecideRepository(base(t, []core.Manifest{undated, img("o", 40, "o")}, Settings{Rules: rules(t, deleteAll), Safeguards: g}))
	d := decisions(p)
	if d["u"] != core.DecisionSkippedSafeguard || d["o"] != core.DecisionDelete {
		t.Fatalf("got %v", d)
	}
}

func TestProtectLastN(t *testing.T) {
	ms := []core.Manifest{img("a", 1, "a"), img("b", 10, "b"), img("c", 20, "c"), img("d", 30, "d")}
	in := base(t, ms, Settings{Rules: rules(t, deleteAll), ProtectInUse: true, Safeguards: Safeguards{ProtectLastN: 2, MaxDeletePercent: 100}})
	in.Usage = inUse("a")
	if got := letters(DecideRepository(in)); got != "bssd" {
		t.Fatalf("got %s", got)
	}
}

func letters(p RepoPlan) string {
	m := map[core.Decision]byte{core.DecisionDelete: 'd', core.DecisionSkippedSafeguard: 's', core.DecisionBlockedInUse: 'b', core.DecisionKeep: 'k'}
	out := make([]byte, 0, len(p.Items))
	for _, it := range p.Items {
		out = append(out, m[it.Decision])
	}
	return string(out)
}

func TestSummary(t *testing.T) {
	p := DecideRepository(base(t, []core.Manifest{img("a", 40, "a"), img("b", 40, "b")}, Settings{
		Rules: rules(t, policy.RuleSpec{Delete: &policy.SelectorSpec{Tags: []string{"a"}}}), Safeguards: Safeguards{MaxDeletePercent: 100},
	}))
	if p.Summary.Total != 2 || p.Summary.ByDecision[core.DecisionDelete] != 1 || p.Summary.ReclaimBytes != 100 || !p.Summary.ReclaimIsBound {
		t.Fatalf("got %+v", p.Summary)
	}
}

// Regression: index children are a hard protection and must be applied before
// safeguards count deletions; otherwise maxDeletePercent counted the children
// of a kept index and blocked the whole repository.
func TestIndexChildrenProtectedBeforeSafeguards(t *testing.T) {
	idx := img("index", 200, "stable")
	idx.Children = []core.Digest{"amd64", "arm64"}
	ms := []core.Manifest{idx, img("amd64", 200), img("arm64", 200), img("orphan", 200), img("other", 200, "x")}
	s := Settings{
		Rules: rules(t, policy.RuleSpec{Delete: &policy.SelectorSpec{Untagged: true}}), ProtectedReferences: []string{"stable"},
		Safeguards: Safeguards{MaxDeletePercent: 50},
	}
	p := DecideRepository(base(t, ms, s))
	d := decisions(p)
	if p.Blocked != nil || d["orphan"] != core.DecisionDelete || d["amd64"] != core.DecisionProtected {
		t.Fatalf("blocked=%v decisions=%v", p.Blocked, d)
	}
}
