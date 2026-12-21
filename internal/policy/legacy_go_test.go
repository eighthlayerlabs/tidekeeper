package policy

import (
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// goFixture reproduces the dataset of the previous Go attempt's strategy tests.
// Tags carry the manifest timestamps because that attempt had no per-tag dates.
func goFixture(t *testing.T) []core.Manifest {
	t.Helper()
	mk := func(d string, tags []string, created, updated string, mib float64) core.Manifest {
		c, u := mustTime(t, created), mustTime(t, updated)
		m := core.Manifest{Digest: core.Digest(d), Created: c, Updated: u, SizeBytes: units.MiB(mib)}
		for _, n := range tags {
			m.Tags = append(m.Tags, core.Tag{Name: n, Created: c, Updated: u})
		}
		return m
	}
	return []core.Manifest{
		mk("d1", []string{"1.2.3", "same"}, "2021-10-12T13:25:17Z", "2021-10-12T13:25:17Z", 87.62),
		mk("d2", []string{"foo-bar-foo", "same"}, "2022-01-02T08:32:22Z", "2022-01-02T08:32:22Z", 29.02),
		mk("d3", []string{"bar-foo"}, "2022-01-25T19:51:07Z", "2022-01-25T19:51:07Z", 54.44),
		mk("d4", []string{"foo-bar"}, "2022-02-08T06:29:33Z", "2023-04-15T20:41:12Z", 245.71),
		mk("d5", []string{"foo"}, "2022-05-14T07:38:12Z", "2022-05-14T07:38:12Z", 16.51),
		mk("d6", []string{"7.8.9-something"}, "2023-03-01T00:09:59Z", "2023-03-01T00:09:59Z", 16.51),
	}
}

// decisions is a compact expectation: d1..d6 -> k (keep), d (delete), u (untag).
type decisions string

func TestLegacyParityWithGo(t *testing.T) {
	ms := goFixture(t)
	now := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	// Adapted from go/…/acr_inventory_strategies_test.go. The old test only listed
	// the digests each strategy selected; here every digest's final outcome is
	// asserted. Deviations, marked "dev:", follow ADR 0008/0009 and grilling D8.
	tests := []struct {
		name     string
		strategy string
		params   map[string]any
		want     decisions
		wantErr  bool
	}{
		{name: "delete_all", strategy: "delete_all", want: "dddddd"},
		{name: "save_all", strategy: "save_all", want: "kkkkkk"},
		{name: "delete_by_tags", strategy: "delete_by_tags", params: map[string]any{"tagsAffected": []any{"foo", "bar-foo"}}, want: "kkdkdk"},
		{name: "save_by_tags_regex", strategy: "save_by_tags_regex", params: map[string]any{"tagRegex": `^[0-9]+\.[0-9]+\.[0-9]+`}, want: "kddddk"},
		// dev: d2 also carries "same", so only foo-bar-foo is removed (untag).
		{name: "delete_by_tags_with_prefix", strategy: "delete_by_tags_with_prefix", params: map[string]any{"tagPrefix": "foo"}, want: "kukddk"},
		{name: "save_by_tags_with_suffix", strategy: "save_by_tags_with_suffix", params: map[string]any{"tagSuffix": "foo"}, want: "dkkdkd"},
		{name: "delete_after_date_created_on", strategy: "delete_after_date_created_on", params: map[string]any{"afterDateCreatedOn": "2022-02-01T00:00:00Z"}, want: "kkkddd"},
		{name: "save_after_date_created_on", strategy: "save_after_date_created_on", params: map[string]any{"afterDateCreatedOn": "2022-02-01T00:00:00Z"}, want: "dddkkk"},
		{name: "after_created_boundary_is_exclusive", strategy: "delete_after_date_created_on", params: map[string]any{"afterDateCreatedOn": "2022-02-08T06:29:33Z"}, want: "kkkkdd"},
		{name: "delete_after_date_last_updated_on", strategy: "delete_after_date_last_updated_on", params: map[string]any{"afterDateLastUpdatedOn": "2023-01-01T00:00:00Z"}, want: "kkkdkd"},
		{name: "save_after_date_last_updated_on", strategy: "save_after_date_last_updated_on", params: map[string]any{"afterDateLastUpdatedOn": "2023-01-01T00:00:00Z"}, want: "dddkdk"},
		{name: "after_last_updated_boundary_is_exclusive", strategy: "delete_after_date_last_updated_on", params: map[string]any{"afterDateLastUpdatedOn": "2023-04-15T20:41:12Z"}, want: "kkkkkk"},
		{name: "delete_before_date_created_on", strategy: "delete_before_date_created_on", params: map[string]any{"beforeDateCreatedOn": "2022-02-01T00:00:00Z"}, want: "dddkkk"},
		{name: "save_before_date_created_on", strategy: "save_before_date_created_on", params: map[string]any{"beforeDateCreatedOn": "2022-02-01T00:00:00Z"}, want: "kkkddd"},
		{name: "before_created_boundary_is_exclusive", strategy: "save_before_date_created_on", params: map[string]any{"beforeDateCreatedOn": "2022-01-25T19:51:07Z"}, want: "kkdddd"},
		{name: "delete_before_date_last_updated_on", strategy: "delete_before_date_last_updated_on", params: map[string]any{"beforeDateLastUpdatedOn": "2022-02-01T00:00:00Z"}, want: "dddkkk"},
		{name: "save_before_date_last_updated_on", strategy: "save_before_date_last_updated_on", params: map[string]any{"beforeDateLastUpdatedOn": "2022-02-01T00:00:00Z"}, want: "kkkddd"},
		{name: "before_last_updated_boundary_is_exclusive", strategy: "delete_before_date_last_updated_on", params: map[string]any{"beforeDateLastUpdatedOn": "2023-04-15T20:41:12Z"}, want: "dddkdd"},
		{name: "delete_larger_than", strategy: "delete_larger_than", params: map[string]any{"largerThanMB": 100.0}, want: "kkkdkk"},
		{name: "save_smaller_than", strategy: "save_smaller_than", params: map[string]any{"smallerThanMB": 20.0}, want: "ddddkk"},
		{name: "delete_newest_by_quantity", strategy: "delete_newest_by_quantity", params: map[string]any{"keepLast": 2.0}, want: "kkkkdd"},
		{name: "save_oldest_by_quantity", strategy: "save_oldest_by_quantity", params: map[string]any{"keepOldest": 2.0}, want: "kkdddd"},
		// dev: duplicates are tags sharing one digest; only surplus tags are removed.
		{name: "delete_newest_duplicates_by_created_on", strategy: "delete_newest_duplicates_by_created_on", want: "uukkkk"},
		{name: "save_newest_duplicates_by_last_updated_on", strategy: "save_newest_duplicates_by_last_updated_on", want: "uukkkk"},
		{name: "delete_oldest_duplicates_by_created_on", strategy: "delete_oldest_duplicates_by_created_on", want: "uukkkk"},
		{name: "save_oldest_duplicates_by_last_updated_on", strategy: "save_oldest_duplicates_by_last_updated_on", want: "uukkkk"},
		{name: "invalid_regex", strategy: "delete_by_tags_regex", params: map[string]any{"tagRegex": "("}, wantErr: true},
		{name: "missing_keep_last", strategy: "delete_newest_by_quantity", wantErr: true},
		{name: "missing_after_created", strategy: "delete_after_date_created_on", wantErr: true},
		{name: "missing_before_last_updated", strategy: "save_before_date_last_updated_on", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules, err := Compile([]RuleSpec{{Strategy: tt.strategy, Params: tt.params}}, "rules")
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got := outcomes(rules, ms, now); got != tt.want {
				t.Fatalf("got %s, want %s", got, tt.want)
			}
		})
	}
}

// outcomes renders the merged decision of every manifest as one letter.
func outcomes(rules []Rule, ms []core.Manifest, now time.Time) decisions {
	b := Evaluate(rules, ms, now)
	letters := map[core.Decision]byte{core.DecisionKeep: 'k', core.DecisionDelete: 'd', core.DecisionUntag: 'u'}
	out := make([]byte, 0, len(ms))
	for _, m := range ms {
		out = append(out, letters[Merge(b[m.Digest], true).Decision])
	}
	return decisions(out)
}
