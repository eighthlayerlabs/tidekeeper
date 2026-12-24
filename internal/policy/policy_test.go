package policy

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

var now = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)

func intp(v int) *int { return &v }

// img builds a manifest created daysAgo days before now with the given tags.
func img(d string, daysAgo int, tags ...string) core.Manifest {
	ts := now.Add(-time.Duration(daysAgo) * 24 * time.Hour)
	m := core.Manifest{Digest: core.Digest(d), Created: ts, Updated: ts}
	for _, t := range tags {
		m.Tags = append(m.Tags, core.Tag{Name: t, Created: ts, Updated: ts})
	}
	return m
}

func mustCompile(t *testing.T, specs ...RuleSpec) []Rule {
	t.Helper()
	rules, err := Compile(specs, "rules")
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func decide(t *testing.T, ms []core.Manifest, untagSurplus bool, specs ...RuleSpec) map[core.Digest]Outcome {
	t.Helper()
	b := Evaluate(mustCompile(t, specs...), ms, now)
	out := map[core.Digest]Outcome{}
	for _, m := range ms {
		out[m.Digest] = Merge(b[m.Digest], untagSurplus)
	}
	return out
}

func TestCompileErrors(t *testing.T) {
	tests := []struct {
		name string
		spec RuleSpec
		path string
	}{
		{"no action", RuleSpec{}, "rules[0]"},
		{"both actions", RuleSpec{Keep: &SelectorSpec{All: true}, Delete: &SelectorSpec{All: true}}, "rules[0]"},
		{"empty selector", RuleSpec{Keep: &SelectorSpec{}}, "rules[0].keep"},
		{"bad regex", RuleSpec{Keep: &SelectorSpec{TagRegex: "("}}, "rules[0].keep.tagRegex"},
		{"negative age", RuleSpec{Delete: &SelectorSpec{OlderThanDays: intp(-1)}}, "rules[0].delete.olderThanDays"},
		{"age twice", RuleSpec{Delete: &SelectorSpec{OlderThanDays: intp(1), OlderThan: "1d"}}, "rules[0].delete"},
		{"bad duration", RuleSpec{Delete: &SelectorSpec{OlderThan: "1 week"}}, "rules[0].delete.olderThan"},
		{"bad date", RuleSpec{Delete: &SelectorSpec{CreatedBefore: "yesterday"}}, "rules[0].delete.createdBefore"},
		{"size without unit", RuleSpec{Delete: &SelectorSpec{LargerThan: "100"}}, "rules[0].delete.largerThan"},
		{"keepLast in delete", RuleSpec{Delete: &SelectorSpec{KeepLast: intp(1)}}, "rules[0].delete.keepLast"},
		{"deleteOldest in keep", RuleSpec{Keep: &SelectorSpec{DeleteOldest: intp(1)}}, "rules[0].keep.deleteOldest"},
		{"two counts", RuleSpec{Keep: &SelectorSpec{Newest: intp(1), Oldest: intp(1)}}, "rules[0].keep"},
		{"two operators", RuleSpec{Keep: &SelectorSpec{Newest: intp(1), SemverKeep: &SemverSpec{PerMajor: 1}}}, "rules[0].keep"},
		{"semver both", RuleSpec{Keep: &SelectorSpec{SemverKeep: &SemverSpec{PerMajor: 1, PerMinor: 1}}}, "rules[0].keep.semverKeep"},
		{"stream no group", RuleSpec{Keep: &SelectorSpec{PerStream: &StreamSpec{Regex: "^main-", Newest: 1}}}, "rules[0].keep.perStream.regex"},
		{"stream zero", RuleSpec{Keep: &SelectorSpec{PerStream: &StreamSpec{Regex: "^(main)-", Newest: 0}}}, "rules[0].keep.perStream.newest"},
		{"quota in keep", RuleSpec{Keep: &SelectorSpec{SizeQuota: "1GB"}}, "rules[0].keep.sizeQuota"},
		{"duplicates in keep", RuleSpec{Keep: &SelectorSpec{Duplicates: &DuplicatesSpec{Keep: "newest", By: "created"}}}, "rules[0].keep.duplicates"},
		{"duplicates bad keep", RuleSpec{Delete: &SelectorSpec{Duplicates: &DuplicatesSpec{Keep: "middle", By: "created"}}}, "rules[0].delete.duplicates.keep"},
		{"untagged with tags", RuleSpec{Delete: &SelectorSpec{Untagged: true, TagPrefix: "x"}}, "rules[0].delete.untagged"},
		{"bad orderBy", RuleSpec{Keep: &SelectorSpec{Newest: intp(1), OrderBy: "pushed"}}, "rules[0].keep.orderBy"},
		{"unknown strategy", RuleSpec{Strategy: "delete_everything"}, "rules[0].strategy"},
		{"strategy and keep", RuleSpec{Strategy: "save_all", Keep: &SelectorSpec{All: true}}, "rules[0]"},
		{"unknown param", RuleSpec{Strategy: "delete_all", Params: map[string]any{"x": 1.0}}, "rules[0].params"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Compile([]RuleSpec{tt.spec}, "rules")
			var fe *FieldError
			if !errors.As(err, &fe) {
				t.Fatalf("want FieldError, got %v", err)
			}
			if fe.Path != tt.path {
				t.Fatalf("path = %q, want %q (%v)", fe.Path, tt.path, err)
			}
		})
	}
}

func TestCompileCollectsAllErrors(t *testing.T) {
	_, err := Compile([]RuleSpec{{Keep: &SelectorSpec{TagRegex: "("}}, {Delete: &SelectorSpec{LargerThan: "1"}}}, "rules")
	if err == nil || !strings.Contains(err.Error(), "rules[0]") || !strings.Contains(err.Error(), "rules[1]") {
		t.Fatalf("expected both errors, got %v", err)
	}
}

func TestKeepWinsOverDelete(t *testing.T) {
	ms := []core.Manifest{img("a", 90, "v1.0.0"), img("b", 60, "v1.1.0"), img("c", 45, "release-7"), img("d", 2, "feature-y")}
	got := decide(t, ms, false,
		RuleSpec{Delete: &SelectorSpec{OlderThanDays: intp(30)}},
		RuleSpec{ID: "versions", Keep: &SelectorSpec{TagPrefix: "v"}},
	)
	want := map[core.Digest]core.Decision{"a": core.DecisionKeep, "b": core.DecisionKeep, "c": core.DecisionDelete, "d": core.DecisionKeep}
	for d, w := range want {
		if got[d].Decision != w {
			t.Errorf("%s: got %s want %s", d, got[d].Decision, w)
		}
	}
	if got["a"].Winner != "versions" || got["d"].Winner != "default" {
		t.Fatalf("winners: %+v", got)
	}
	if len(got["a"].Votes) != 2 {
		t.Fatalf("losing votes must be kept: %+v", got["a"].Votes)
	}
}

func TestRuleOrderIsIrrelevant(t *testing.T) {
	ms := []core.Manifest{img("a", 90, "v1"), img("b", 60, "x"), img("c", 1, "y")}
	r1 := RuleSpec{Delete: &SelectorSpec{OlderThanDays: intp(30)}}
	r2 := RuleSpec{Keep: &SelectorSpec{TagPrefix: "v"}}
	a, b := decide(t, ms, false, r1, r2), decide(t, ms, false, r2, r1)
	for _, m := range ms {
		if a[m.Digest].Decision != b[m.Digest].Decision {
			t.Fatalf("order changed outcome for %s", m.Digest)
		}
	}
}

func TestCountRulesUseTheWholeSetNotSurvivors(t *testing.T) {
	// keepLast counts over all manifests, regardless of what other rules delete:
	// the newest two are d and the untagged e, so e is kept despite rules 0 and 2.
	ms := []core.Manifest{img("a", 90, "a"), img("b", 60, "b"), img("c", 45, "c"), img("d", 2, "d"), img("e", 35)}
	got := decide(t, ms, false,
		RuleSpec{Delete: &SelectorSpec{OlderThanDays: intp(30)}},
		RuleSpec{Keep: &SelectorSpec{KeepLast: intp(2)}},
		RuleSpec{Delete: &SelectorSpec{Untagged: true}},
	)
	if got["d"].Decision != core.DecisionKeep || got["e"].Decision != core.DecisionKeep || got["c"].Decision != core.DecisionDelete {
		t.Fatalf("got %+v", got)
	}
}

func TestCountWithinOwnSelector(t *testing.T) {
	ms := []core.Manifest{img("r1", 10, "release-1"), img("r2", 5, "release-2"), img("m", 1, "main-9")}
	got := decide(t, ms, false, RuleSpec{Keep: &SelectorSpec{TagPrefix: "release-", KeepLast: intp(1)}}, RuleSpec{Delete: &SelectorSpec{All: true}})
	if got["r2"].Decision != core.DecisionKeep || got["r1"].Decision != core.DecisionDelete || got["m"].Decision != core.DecisionDelete {
		t.Fatalf("got %+v", got)
	}
}

func TestPartialTagDeleteNeverDeletesSharedDigest(t *testing.T) {
	ms := []core.Manifest{img("a", 1, "feature-x", "v1.0")}
	rule := RuleSpec{Delete: &SelectorSpec{TagPrefix: "feature-"}}
	if got := decide(t, ms, false, rule)["a"]; got.Decision != core.DecisionKeep {
		t.Fatalf("without untagSurplusTags the digest must be kept, got %+v", got)
	}
	got := decide(t, ms, true, rule)["a"]
	if got.Decision != core.DecisionUntag || !slices.Equal(got.UntagTags, []string{"feature-x"}) {
		t.Fatalf("with untagSurplusTags only feature-x is removed, got %+v", got)
	}
}

func TestKeepMatchedTagsAreNeverUntagged(t *testing.T) {
	ms := []core.Manifest{img("a", 1, "feature-x", "v1.0")}
	got := decide(t, ms, true, RuleSpec{Delete: &SelectorSpec{All: true, TagRegex: "."}}, RuleSpec{Keep: &SelectorSpec{Tags: []string{"v1.0"}}})["a"]
	if got.Decision != core.DecisionKeep {
		t.Fatalf("got %+v", got)
	}
}

func TestDuplicatesUntagSurplusTags(t *testing.T) {
	ts := now.Add(-48 * time.Hour)
	m := core.Manifest{Digest: "a", Created: ts, Tags: []core.Tag{
		{Name: "old", Created: ts, Updated: ts.Add(3 * time.Hour)},
		{Name: "new", Created: ts.Add(time.Hour), Updated: ts.Add(time.Hour)},
	}}
	tests := []struct {
		keep, by string
		want     []string
	}{
		{"newest", "created", []string{"old"}},
		{"oldest", "created", []string{"new"}},
		{"newest", "updated", []string{"new"}},
		{"oldest", "updated", []string{"old"}},
	}
	for _, tt := range tests {
		t.Run(tt.keep+"/"+tt.by, func(t *testing.T) {
			got := decide(t, []core.Manifest{m}, false, RuleSpec{Delete: &SelectorSpec{Duplicates: &DuplicatesSpec{Keep: tt.keep, By: tt.by}}})["a"]
			if got.Decision != core.DecisionUntag || !slices.Equal(got.UntagTags, tt.want) {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestSemverKeep(t *testing.T) {
	ms := []core.Manifest{
		img("a", 9, "v1.0.0"), img("b", 8, "v1.1.0"), img("c", 7, "v1.2.0"),
		img("d", 6, "2.0.0"), img("e", 5, "2.1.0-rc.1"), img("f", 4, "latest"), img("g", 3, "v1.2.0+build.5"),
	}
	keep := func(spec SemverSpec) string {
		got := decide(t, ms, false, RuleSpec{Keep: &SelectorSpec{SemverKeep: &spec}}, RuleSpec{Delete: &SelectorSpec{All: true}})
		var kept []string
		for _, m := range ms {
			if got[m.Digest].Decision == core.DecisionKeep {
				kept = append(kept, string(m.Digest))
			}
		}
		return strings.Join(kept, "")
	}
	// v1.2.0 and v1.2.0+build.5 share precedence, so both are kept as one version.
	if got := keep(SemverSpec{PerMajor: 2}); got != "bcdg" {
		t.Fatalf("perMajor 2: got %s", got)
	}
	// 2.1.0-rc.1 > 2.0.0 (the minor version decides before the pre-release).
	if got := keep(SemverSpec{PerMajor: 1, IncludePrerelease: true}); got != "ceg" {
		t.Fatalf("includePrerelease: got %s", got)
	}
	if got := keep(SemverSpec{PerMinor: 1}); got != "abcdg" {
		t.Fatalf("perMinor 1: got %s", got)
	}
}

func TestSemverPrecedence(t *testing.T) {
	ordered := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1", "1.1.0", "2.0.0"}
	for i := 1; i < len(ordered); i++ {
		a, okA := parseSemver(ordered[i-1])
		b, okB := parseSemver(ordered[i])
		if !okA || !okB || a.compare(b) >= 0 {
			t.Fatalf("%s should be < %s", ordered[i-1], ordered[i])
		}
	}
	for _, bad := range []string{"1.0", "01.0.0", "1.0.0-", "1.0.0-a..b", "x.y.z", ""} {
		if _, ok := parseSemver(bad); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
}

func TestPerStream(t *testing.T) {
	ms := []core.Manifest{img("m1", 5, "main-1"), img("m2", 4, "main-2"), img("r1", 3, "release-1-a"), img("r2", 2, "release-1-b"), img("x", 1, "other")}
	got := decide(t, ms, false, RuleSpec{Keep: &SelectorSpec{PerStream: &StreamSpec{Regex: `^(main|release-\d+)-`, Newest: 1}}}, RuleSpec{Delete: &SelectorSpec{All: true}})
	for d, w := range map[core.Digest]core.Decision{"m1": "delete", "m2": "keep", "r1": "delete", "r2": "keep", "x": "delete"} {
		if got[d].Decision != w {
			t.Errorf("%s: got %s want %s", d, got[d].Decision, w)
		}
	}
}

func TestSizeQuotaDeletesOldestUntilUnderQuota(t *testing.T) {
	ms := []core.Manifest{img("a", 3), img("b", 2), img("c", 1)}
	for i := range ms {
		ms[i].SizeBytes = 400
	}
	got := decide(t, ms, false, RuleSpec{Delete: &SelectorSpec{All: true, SizeQuota: "800B"}})
	if got["a"].Decision != core.DecisionDelete || got["b"].Decision != core.DecisionKeep || got["c"].Decision != core.DecisionKeep {
		t.Fatalf("got %+v", got)
	}
}

func TestFilters(t *testing.T) {
	pulled := now.Add(-100 * 24 * time.Hour)
	recent := now.Add(-time.Hour)
	a := img("a", 50, "x")
	a.LastPulled, a.SizeBytes, a.Platform, a.Annotations = &pulled, 100, "linux/amd64", map[string]string{"team": "a"}
	b := img("b", 5, "y")
	b.LastPulled, b.SizeBytes, b.Platform = &recent, 10, "linux/arm64"
	c := img("c", 50) // never pulled: unknown, never matches notPulledSinceDays
	ms := []core.Manifest{a, b, c}
	tests := []struct {
		name string
		sel  SelectorSpec
		want string
	}{
		{"older than", SelectorSpec{OlderThan: "30d"}, "ac"},
		{"not pulled", SelectorSpec{NotPulledSinceDays: intp(30)}, "a"},
		{"larger", SelectorSpec{LargerThan: "50B"}, "a"},
		{"smaller", SelectorSpec{SmallerThan: "50B"}, "bc"},
		{"platform", SelectorSpec{Platform: "linux/ARM64"}, "b"},
		{"annotations", SelectorSpec{Annotations: map[string]string{"team": "a"}}, "a"},
		{"untagged", SelectorSpec{Untagged: true}, "c"},
		{"created after date", SelectorSpec{CreatedAfter: now.Add(-10 * 24 * time.Hour).Format("2006-01-02")}, "b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sel := tt.sel
			got := decide(t, ms, false, RuleSpec{Delete: &sel})
			var deleted string
			for _, m := range ms {
				if got[m.Digest].Decision == core.DecisionDelete {
					deleted += string(m.Digest)
				}
			}
			if deleted != tt.want {
				t.Fatalf("got %q want %q", deleted, tt.want)
			}
		})
	}
}

// TestUnknownDatesNeverMatchDateCriteria: a zero date (generic OCI image
// without a "created" field) must not look infinitely old.
func TestUnknownDatesNeverMatchDateCriteria(t *testing.T) {
	ms := []core.Manifest{{Digest: "u", Tags: []core.Tag{{Name: "x"}}}, img("o", 50, "y")}
	for _, sel := range []SelectorSpec{
		{OlderThan: "30d"},
		{OlderThan: "30d", AgeBy: "updated"},
		{CreatedBefore: now.Format("2006-01-02")},
		{CreatedAfter: "1900-01-01"},
	} {
		got := decide(t, ms, false, RuleSpec{Delete: &sel})
		if got["u"].Decision == core.DecisionDelete {
			t.Fatalf("%+v: unknown date matched", sel)
		}
	}
	if got := decide(t, ms, false, RuleSpec{Delete: &SelectorSpec{All: true}}); got["u"].Decision != core.DecisionDelete {
		t.Fatal("criteria without dates still apply to undated manifests")
	}
}

func TestNewestOrderByUpdated(t *testing.T) {
	a, b := img("a", 10, "a"), img("b", 5, "b")
	a.Updated = now
	got := decide(t, []core.Manifest{a, b}, false, RuleSpec{Keep: &SelectorSpec{Newest: intp(1), OrderBy: "updated"}}, RuleSpec{Delete: &SelectorSpec{All: true}})
	if got["a"].Decision != core.DecisionKeep || got["b"].Decision != core.DecisionDelete {
		t.Fatalf("got %+v", got)
	}
}

// --- Regression tests for the known bugs of the previous Python attempt (rr/). ---

// Bug 1: save_oldest_duplicates_by_last_updated_on called the created_on variant.
func TestRegressionRR1DuplicatesUseRequestedTimestamp(t *testing.T) {
	want := map[string]DuplicatesSpec{
		"save_oldest_duplicates_by_last_updated_on":   {Keep: "oldest", By: "updated"},
		"save_oldest_duplicates_by_created_on":        {Keep: "oldest", By: "created"},
		"save_newest_duplicates_by_last_updated_on":   {Keep: "newest", By: "updated"},
		"delete_oldest_duplicates_by_last_updated_on": {Keep: "newest", By: "updated"},
		"delete_newest_duplicates_by_created_on":      {Keep: "oldest", By: "created"},
	}
	for name, w := range want {
		rules := mustCompile(t, RuleSpec{Strategy: name})
		if len(rules) != 1 || rules[0].Sel.Duplicates == nil || *rules[0].Sel.Duplicates != w {
			t.Errorf("%s: got %+v want %+v", name, rules, w)
		}
	}
}

// Bug 2: delete_by_tags raised KeyError when one record matched two tags.
func TestRegressionRR2DigestMatchingSeveralTags(t *testing.T) {
	ms := []core.Manifest{img("a", 1, "x", "y")}
	got := decide(t, ms, false, RuleSpec{Strategy: "delete_by_tags", Params: map[string]any{"tagsAffected": []any{"x", "y"}}})
	if got["a"].Decision != core.DecisionDelete {
		t.Fatalf("got %+v", got["a"])
	}
}

// Bug 3: prefix/suffix/regex returned a tuple while the rest returned a dict.
// Every legacy strategy must compile to the same Rule type.
func TestRegressionRR3EveryStrategyCompilesUniformly(t *testing.T) {
	sample := map[string]map[string]any{
		"by_tags": {"tagsAffected": []any{"a"}}, "by_tags_regex": {"tagRegex": "a"}, "by_tags_with_prefix": {"tagPrefix": "a"},
		"by_tags_with_suffix": {"tagSuffix": "a"}, "after_date_created_on": {"afterDateCreatedOn": "2022-01-01T00:00:00Z"},
		"after_date_last_updated_on": {"afterDateLastUpdatedOn": "2022-01-01"}, "before_date_created_on": {"beforeDateCreatedOn": "20220101T000000Z"},
		"before_date_last_updated_on": {"beforeDateLastUpdatedOn": "2022-01-01"}, "larger_than": {"largerThanMB": 1.0},
		"large_than": {"largerThanMB": 1.0}, "smaller_than": {"smallerThanMB": 1.0}, "small_than": {"smallerThanMB": 1.0},
		"newest_by_quantity": {"keepLast": 1.0}, "oldest_by_quantity": {"keepOldest": 1.0}, "by_retention": {"retention": 1.0},
		"by_retention_by_tags": {"retention": 1.0, "tags": []any{"a"}}, "all": nil,
	}
	for family, params := range sample {
		for _, prefix := range []string{"save_", "delete_"} {
			if _, err := Compile([]RuleSpec{{Strategy: prefix + family, Params: params}}, "rules"); err != nil {
				t.Errorf("%s%s: %v", prefix, family, err)
			}
		}
	}
	for family := range legacyDuplicates {
		for _, prefix := range []string{"save_", "delete_"} {
			if _, err := Compile([]RuleSpec{{Strategy: prefix + family}}, "rules"); err != nil {
				t.Errorf("%s%s: %v", prefix, family, err)
			}
		}
	}
}

// Bug 4: images were indexed by created_on with one-second resolution, so two
// images pushed in the same second overwrote each other.
func TestRegressionRR4SameSecondImagesAreDistinct(t *testing.T) {
	ts := now.Add(-time.Hour)
	ms := []core.Manifest{{Digest: "a", Created: ts, Tags: []core.Tag{{Name: "a"}}}, {Digest: "b", Created: ts, Tags: []core.Tag{{Name: "b"}}}}
	got := decide(t, ms, false, RuleSpec{Keep: &SelectorSpec{Newest: intp(1)}}, RuleSpec{Delete: &SelectorSpec{All: true}})
	if len(got) != 2 || got["a"].Decision != core.DecisionKeep || got["b"].Decision != core.DecisionDelete {
		t.Fatalf("both images must be present and ordered deterministically: %+v", got)
	}
}

// Bug 6 (undeclared dependencies) is covered by `make deps`: go mod tidy -diff
// and the registry check in hack/deps.sh. Bug 5 (dry_run ignored) is covered in
// the decision and authz packages.

func TestLegacyListPatternsEmulateRR(t *testing.T) {
	ms := []core.Manifest{img("a", 1, "1.2.3"), img("b", 1, "x1.2.3"), img("c", 1, "foo-bar")}
	got := decide(t, ms, false, RuleSpec{Strategy: "delete_by_tags_regex", Params: map[string]any{"tagRegex": []any{`\d+\.\d+`, "foo"}}})
	if got["a"].Decision != core.DecisionDelete || got["b"].Decision != core.DecisionKeep || got["c"].Decision != core.DecisionDelete {
		t.Fatalf("re.match semantics (anchored at start) expected: %+v", got)
	}
	got = decide(t, ms, false, RuleSpec{Strategy: "delete_by_tags_with_suffix", Params: map[string]any{"tagSuffix": []any{".3", "bar"}}})
	if got["a"].Decision != core.DecisionDelete || got["c"].Decision != core.DecisionDelete {
		t.Fatalf("suffix list: %+v", got)
	}
}

func FuzzSemver(f *testing.F) {
	for _, s := range []string{"1.2.3", "v1.0.0-rc.1+b", "01.2.3", "1.2", ""} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, ok := parseSemver(s)
		if ok && v.compare(v) != 0 {
			t.Fatalf("version not equal to itself: %q", s)
		}
	})
}

func FuzzCompileTagRegex(f *testing.F) {
	for _, s := range []string{"^v", "(", "a{1000000}", `\d+`} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, re string) {
		rules, err := Compile([]RuleSpec{{Delete: &SelectorSpec{TagRegex: re}}}, "rules")
		if err == nil {
			_ = Evaluate(rules, []core.Manifest{img("a", 1, "v1"), img("b", 1)}, now)
		}
	})
}

// TestUnnamedRuleIDsFollowTheConfiguration: a save_* strategy expands to
// two rules, but the next unnamed rule keeps its configuration position.
func TestUnnamedRuleIDsFollowTheConfiguration(t *testing.T) {
	days := 30
	rs, err := Compile([]RuleSpec{
		{Strategy: "save_newest_by_quantity", Params: map[string]any{"keepLast": float64(3)}},
		{Delete: &SelectorSpec{OlderThanDays: &days}},
	}, "rules")
	if err != nil {
		t.Fatal(err)
	}
	if last := rs[len(rs)-1].ID; last != "rules[1]" {
		t.Errorf("want rules[1], got %s", last)
	}
}

func TestDescribeDateBounds(t *testing.T) {
	rs, err := Compile([]RuleSpec{{ID: "d", Delete: &SelectorSpec{CreatedBefore: "2026-01-01T00:00:00Z", UpdatedAfter: "2025-06-01T00:00:00Z"}}}, "rules")
	if err != nil {
		t.Fatal(err)
	}
	got := Describe(rs[0])
	if !strings.Contains(got, "createdBefore=2026-01-01T00:00:00Z") || !strings.Contains(got, "updatedAfter=2025-06-01T00:00:00Z") {
		t.Errorf("date bounds are described: %q", got)
	}
}
