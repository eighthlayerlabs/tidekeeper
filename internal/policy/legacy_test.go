package policy

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// rrRecord is one tag record of the previous Python attempt's dataset.
type rrRecord struct {
	Digest  string  `json:"digest"`
	Tag     string  `json:"tag"`
	Created string  `json:"created"`
	Updated string  `json:"updated"`
	SizeMiB float64 `json:"sizeMiB"`
}

type rrCase struct {
	Name         string         `json:"name"`
	Strategy     string         `json:"strategy"`
	Params       map[string]any `json:"params"`
	DeletedTags  []string       `json:"deletedTags"`
	RetainedTags []string       `json:"retainedTags"`
}

// rrDeviationsFile pins, per case, every digest whose outcome intentionally
// differs from rr/, with its category. Regenerate with UPDATE_GOLDEN=1 after a
// deliberate semantic change and review the diff.
const rrDeviationsFile = "../../test/fixtures/legacy/rr_deviations.json"

// deviation explains why tidekeeper differs from rr/ for one case.
type deviation struct {
	Category string   `json:"category"`
	Digests  []string `json:"digests"`
}

// Categories of intentional deviation, each backed by a grilling decision or ADR.
const (
	devSharedDigest = "per-digest decision: tags sharing a digest move together (ADR 0008, 0009)"
	devDuplicates   = "duplicates only remove surplus tags; rr/ save_*_duplicates deleted every other image (grilling D8)"
	devCounting     = "count rules rank digests, not tags: a shared digest takes one position (ADR 0008)"
	devRRUpdatedBug = "rr/ *_duplicates_by_last_updated_on sorted by creation time; tidekeeper uses the update time"
)

func categorize(c rrCase, lines []string, multiTag map[string]bool) string {
	switch {
	case contains(c.Strategy, "duplicates") && strings.HasPrefix(c.Strategy, "delete_"):
		return devRRUpdatedBug
	case contains(c.Strategy, "duplicates"):
		return devDuplicates
	case allShared(lines, multiTag):
		return devSharedDigest
	default:
		return devCounting
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func allShared(lines []string, multiTag map[string]bool) bool {
	for _, l := range lines {
		if !multiTag[l[:len("sha256:d00")]] {
			return false
		}
	}
	return true
}

func loadRR(t *testing.T) ([]core.Manifest, []rrCase) {
	t.Helper()
	var ds struct {
		Records []rrRecord `json:"records"`
	}
	readJSON(t, "../../test/fixtures/legacy/rr_dataset.json", &ds)
	var cases []rrCase
	readJSON(t, "../../test/fixtures/legacy/rr_cases.json", &cases)
	return rrManifests(t, ds.Records), cases
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

// rrManifests groups tag records by digest: the manifest is created with its
// first tag and updated with its latest update.
func rrManifests(t *testing.T, recs []rrRecord) []core.Manifest {
	t.Helper()
	byDigest := map[string]*core.Manifest{}
	var order []string
	for _, r := range recs {
		c, u := mustTime(t, r.Created), mustTime(t, r.Updated)
		m, ok := byDigest[r.Digest]
		if !ok {
			m = &core.Manifest{Digest: core.Digest(r.Digest), Created: c, Updated: u, SizeBytes: units.MiB(r.SizeMiB)}
			byDigest[r.Digest] = m
			order = append(order, r.Digest)
		}
		m.Tags = append(m.Tags, core.Tag{Name: r.Tag, Created: c, Updated: u})
		if c.Before(m.Created) {
			m.Created = c
		}
		if u.After(m.Updated) {
			m.Updated = u
		}
	}
	out := make([]core.Manifest, 0, len(order))
	for _, d := range order {
		out = append(out, *byDigest[d])
	}
	return out
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// rrExpected converts rr's per-tag result into a per-digest outcome.
func rrExpected(m core.Manifest, deleted []string) core.Decision {
	n := 0
	for _, t := range m.TagNames() {
		if slices.Contains(deleted, t) {
			n++
		}
	}
	switch n {
	case 0:
		return core.DecisionKeep
	case len(m.Tags):
		return core.DecisionDelete
	default:
		return core.DecisionUntag
	}
}

// rrRemovedTags lists the digest's tags that rr/ deleted, sorted.
func rrRemovedTags(m core.Manifest, deleted []string) []string {
	var out []string
	for _, t := range m.TagNames() {
		if slices.Contains(deleted, t) {
			out = append(out, t)
		}
	}
	return out
}

func TestLegacyParityWithRR(t *testing.T) {
	ms, cases := loadRR(t)
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	mismatches := map[string][]string{}
	for _, c := range cases {
		rules, err := Compile([]RuleSpec{{Strategy: c.Strategy, Params: c.Params}}, "rules")
		if err != nil {
			t.Fatalf("%s: compile: %v", c.Name, err)
		}
		ballot := Evaluate(rules, ms, now)
		for _, m := range ms {
			out := Merge(ballot[m.Digest], true)
			want, wantTags := rrExpected(m, c.DeletedTags), rrRemovedTags(m, c.DeletedTags)
			if out.Decision != want || (want == core.DecisionUntag && !slices.Equal(out.UntagTags, wantTags)) {
				mismatches[c.Name] = append(mismatches[c.Name], fmt.Sprintf("%s %v: rr=%s%v tidekeeper=%s%v",
					m.Digest, m.TagNames(), want, wantTags, out.Decision, out.UntagTags))
			}
		}
	}
	got := classify(cases, ms, mismatches)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		writeJSON(t, rrDeviationsFile, got)
	}
	var want map[string]deviation
	readJSON(t, rrDeviationsFile, &want)
	for name := range mergeKeys(got, want) {
		g, w := got[name], want[name]
		if g.Category != w.Category || !slices.Equal(g.Digests, w.Digests) {
			t.Errorf("%s: deviation from rr/ changed\n got  %+v\n want %+v", name, g, w)
		}
	}
}

// classify turns raw mismatches into categorized deviations.
func classify(cases []rrCase, ms []core.Manifest, mismatches map[string][]string) map[string]deviation {
	multiTag := map[string]bool{}
	for _, m := range ms {
		multiTag[string(m.Digest)] = len(m.Tags) > 1
	}
	out := map[string]deviation{}
	for _, c := range cases {
		lines, ok := mismatches[c.Name]
		if !ok {
			continue
		}
		slices.Sort(lines)
		out[c.Name] = deviation{Category: categorize(c, lines, multiTag), Digests: lines}
	}
	return out
}

func mergeKeys(a, b map[string]deviation) map[string]bool {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	return keys
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
