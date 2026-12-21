package decision

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// scenario is a random but reproducible repository, usage set and policy.
type scenario struct {
	in Input
}

func randomScenario(t *testing.T, r *rand.Rand) scenario {
	t.Helper()
	n := 1 + r.IntN(25)
	ms := make([]core.Manifest, n)
	var used []string
	for i := range ms {
		d := fmt.Sprintf("sha256:%03d", i)
		tags := randomTags(r, i)
		ms[i] = img(d, r.IntN(120), tags...)
		if r.IntN(4) == 0 {
			used = append(used, d)
		}
	}
	specs := randomRules(r)
	compiled, err := policy.Compile(specs, "rules")
	if err != nil {
		t.Fatalf("random rules must compile: %v", err)
	}
	g := Safeguards{MinKeep: r.IntN(4), MinAge: time.Duration(r.IntN(30)) * 24 * time.Hour, MaxDeletePercent: float64(20 + r.IntN(81)), ProtectLastN: r.IntN(3)}
	in := Input{
		Registry: reg, Repository: "app", Manifests: ms, Now: now, Usage: inUse(used...),
		Settings: Settings{Rules: compiled, ProtectInUse: true, UntagSurplusTags: r.IntN(2) == 0, Safeguards: g},
	}
	return scenario{in: in}
}

func randomTags(r *rand.Rand, i int) []string {
	pool := []string{"v1.0.0", "v1.1.0", "v2.0.0", "latest", "main-1", "main-2", "release-1-a", "feature-x"}
	var tags []string
	for k := 0; k < r.IntN(3); k++ {
		tags = append(tags, fmt.Sprintf("%s-%d", pool[r.IntN(len(pool))], i))
	}
	return tags
}

func randomRules(r *rand.Rand) []policy.RuleSpec {
	n := func(v int) *int { return &v }
	candidates := []policy.RuleSpec{
		{Delete: &policy.SelectorSpec{OlderThanDays: n(r.IntN(90))}},
		{Delete: &policy.SelectorSpec{Untagged: true}},
		{Delete: &policy.SelectorSpec{All: true}},
		{Delete: &policy.SelectorSpec{TagPrefix: "feature"}},
		{Keep: &policy.SelectorSpec{KeepLast: n(r.IntN(5))}},
		{Keep: &policy.SelectorSpec{TagPrefix: "v"}},
		{Delete: &policy.SelectorSpec{Duplicates: &policy.DuplicatesSpec{Keep: "newest", By: "created"}}},
	}
	var out []policy.RuleSpec
	for _, c := range candidates {
		if r.IntN(2) == 0 {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		out = append(out, candidates[2])
	}
	return out
}

const propertyRuns = 500

// TestPropertyInUseNeverRemoved: with protectInUse, nothing in use is deleted or untagged.
func TestPropertyInUseNeverRemoved(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i < propertyRuns; i++ {
		sc := randomScenario(t, r)
		for _, it := range DecideRepository(sc.in).Items {
			if len(it.Usage) > 0 && it.Decision.Removes() {
				t.Fatalf("run %d: in-use %s got %s", i, it.Digest, it.Decision)
			}
		}
	}
}

// TestPropertyDeterministicOrder: input order never changes the plan.
func TestPropertyDeterministicOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for i := 0; i < propertyRuns; i++ {
		sc := randomScenario(t, r)
		a := DecideRepository(sc.in)
		shuffled := sc.in
		shuffled.Manifests = append([]core.Manifest(nil), sc.in.Manifests...)
		r.Shuffle(len(shuffled.Manifests), func(x, y int) {
			shuffled.Manifests[x], shuffled.Manifests[y] = shuffled.Manifests[y], shuffled.Manifests[x]
		})
		if b := DecideRepository(shuffled); !reflect.DeepEqual(a, b) {
			t.Fatalf("run %d: plan depends on input order", i)
		}
	}
}

// TestPropertySafeguardsHold: minAge, minKeep and maxDeletePercent are never exceeded.
func TestPropertySafeguardsHold(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for i := 0; i < propertyRuns; i++ {
		sc := randomScenario(t, r)
		p := DecideRepository(sc.in)
		g := sc.in.Settings.Safeguards
		deleted := 0
		for _, it := range p.Items {
			if it.Decision.Removes() && it.Created.After(now.Add(-g.MinAge)) {
				t.Fatalf("run %d: %s removed inside minAge", i, it.Digest)
			}
			if it.Decision == core.DecisionDelete {
				deleted++
			}
		}
		total := len(p.Items)
		if total-deleted < min(g.MinKeep, total) {
			t.Fatalf("run %d: %d remain < minKeep %d", i, total-deleted, g.MinKeep)
		}
		if float64(deleted)*100/float64(total) > g.MaxDeletePercent {
			t.Fatalf("run %d: deleted %d/%d > %.0f%%", i, deleted, total, g.MaxDeletePercent)
		}
	}
}

// TestPropertyProtectionsOnlySave: hard protections and safeguards never add removals.
func TestPropertyProtectionsOnlySave(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for i := 0; i < propertyRuns; i++ {
		sc := randomScenario(t, r)
		withGuards := DecideRepository(sc.in)
		bare := sc.in
		bare.Settings.ProtectInUse = false
		bare.Settings.Safeguards = Safeguards{MaxDeletePercent: 100}
		bare.Usage = usage.NewIndex()
		raw := decisions(DecideRepository(bare))
		for _, it := range withGuards.Items {
			if it.Decision.Removes() && !raw[it.Digest].Removes() {
				t.Fatalf("run %d: %s removed only because of protections", i, it.Digest)
			}
		}
	}
}
