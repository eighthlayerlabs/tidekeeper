package policy

import (
	"slices"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// Ballot collects every rule's votes per manifest digest.
type Ballot map[core.Digest]*Votes

// Votes are the opinions about one manifest.
type Votes struct {
	All      []core.Vote
	Keep     []string            // rule IDs voting keep
	Delete   []string            // rule IDs voting a full delete
	KeepTags map[string]bool     // tags explicitly matched by keep rules
	Untag    map[string][]string // tag -> rule IDs proposing to remove it
	dupUntag map[string]bool     // tags proposed by duplicates rules (always applied)
}

// match is one manifest selected by a rule.
type match struct {
	m       core.Manifest
	full    bool     // the whole manifest matches (vs. only some tags)
	tags    []string // matched tags (keep) or tags to remove (partial delete)
	dupTags []string // surplus tags found by a duplicates operator
}

// Evaluate runs every rule over the repository's manifests at reference time now.
func Evaluate(rules []Rule, ms []core.Manifest, now time.Time) Ballot {
	return EvaluateIn(rules, ms, ms, now)
}

// EvaluateIn is Evaluate where repo lists every manifest of the repository
// (evaluated or not): orphanReferrers checks subjects against it.
func EvaluateIn(rules []Rule, ms, repo []core.Manifest, now time.Time) Ballot {
	b := Ballot{}
	for _, m := range ms {
		b[m.Digest] = &Votes{KeepTags: map[string]bool{}, Untag: map[string][]string{}, dupUntag: map[string]bool{}}
	}
	present := make(map[core.Digest]bool, len(repo))
	for _, m := range repo {
		present[m.Digest] = true
	}
	for _, r := range rules {
		for _, mt := range evaluateRule(r, ms, present, now) {
			b[mt.m.Digest].record(r, mt)
		}
	}
	return b
}

// HasOrphanReferrers reports whether any rule uses orphanReferrers.
func HasOrphanReferrers(rules []Rule) bool {
	return slices.ContainsFunc(rules, func(r Rule) bool { return r.Sel.OrphanReferrers })
}

// OrphanRules returns the rules that use orphanReferrers.
func OrphanRules(rules []Rule) []Rule {
	var out []Rule
	for _, r := range rules {
		if r.Sel.OrphanReferrers {
			out = append(out, r)
		}
	}
	return out
}

// record stores one rule's selection in the manifest's votes.
func (v *Votes) record(r Rule, mt match) {
	switch {
	case len(mt.dupTags) > 0:
		for _, t := range mt.dupTags {
			v.Untag[t] = append(v.Untag[t], r.ID)
			v.dupUntag[t] = true
		}
		v.All = append(v.All, core.Vote{Rule: r.ID, Action: "untag"})
	case r.Action == ActionKeep:
		v.Keep = append(v.Keep, r.ID)
		for _, t := range mt.tags {
			v.KeepTags[t] = true
		}
		v.All = append(v.All, core.Vote{Rule: r.ID, Action: "keep"})
	case mt.full:
		v.Delete = append(v.Delete, r.ID)
		v.All = append(v.All, core.Vote{Rule: r.ID, Action: "delete"})
	default:
		for _, t := range mt.tags {
			v.Untag[t] = append(v.Untag[t], r.ID)
		}
		v.All = append(v.All, core.Vote{Rule: r.ID, Action: "untag"})
	}
}

// evaluateRule filters the manifests and applies the rule's selection operator.
func evaluateRule(r Rule, ms []core.Manifest, present map[core.Digest]bool, now time.Time) []match {
	var filtered []match
	for _, m := range ms {
		if r.Sel.OrphanReferrers {
			if subject, ok := m.Referent(); !ok || present[subject] {
				continue
			}
		}
		if mt, ok := filterOne(r, m, now); ok {
			filtered = append(filtered, mt)
		}
	}
	return applyOperator(r.Sel, filtered, ms)
}

// filterOne checks non-tag criteria, then tag criteria. A delete rule matches a
// manifest fully only when every tag matches; otherwise the matching tags become
// untag candidates, so a shared digest is never deleted by a rule that did not
// select all of its tags.
func filterOne(r Rule, m core.Manifest, now time.Time) (match, bool) {
	s := r.Sel
	if s.Untagged && !m.IsUntagged() {
		return match{}, false
	}
	if !passesFilters(s, m, now) {
		return match{}, false
	}
	if !s.hasTagCriteria() {
		return match{m: m, full: true}, true
	}
	var matched []string
	for _, name := range m.TagNames() {
		if s.matchTag(name) {
			matched = append(matched, name)
		}
	}
	if len(matched) == 0 {
		return match{}, false
	}
	full := r.Action == ActionKeep || len(matched) == len(m.Tags)
	return match{m: m, full: full, tags: matched}, true
}

// passesFilters evaluates date, size, pull, platform and annotation criteria.
// Date bounds are exclusive, matching the previous tools' boundary tests.
func passesFilters(s Selector, m core.Manifest, now time.Time) bool {
	return passesDates(s, m, now) && passesSizes(s, m) && passesPull(s, m, now) && passesMeta(s, m)
}

// passesDates evaluates age and date bounds. An unknown (zero) date never
// matches a date criterion: generic OCI registries only expose optional,
// builder-set dates, and treating "unknown" as "very old" would delete.
func passesDates(s Selector, m core.Manifest, now time.Time) bool {
	if s.OlderThan != nil {
		d := dateOf(m, s.AgeBy)
		if d.IsZero() || !d.Before(now.Add(-*s.OlderThan)) {
			return false
		}
	}
	return within(m.Created, s.CreatedAfter, s.CreatedBefore) && within(m.Updated, s.UpdatedAfter, s.UpdatedBefore)
}

// within reports after < t < before for the bounds that are set; an unknown
// (zero) t never satisfies a bound.
func within(t time.Time, after, before *time.Time) bool {
	if (after != nil || before != nil) && t.IsZero() {
		return false
	}
	if after != nil && !t.After(*after) {
		return false
	}
	return before == nil || t.Before(*before)
}

func passesSizes(s Selector, m core.Manifest) bool {
	if s.LargerThan != nil && m.SizeBytes <= *s.LargerThan {
		return false
	}
	return s.SmallerThan == nil || m.SizeBytes < *s.SmallerThan
}

// passesPull requires a known last-pull time: an unknown value never matches,
// which keeps notPulledSinceDays conservative.
func passesPull(s Selector, m core.Manifest, now time.Time) bool {
	if s.NotPulledFor == nil {
		return true
	}
	return m.LastPulled != nil && m.LastPulled.Before(now.Add(-*s.NotPulledFor))
}

func passesMeta(s Selector, m core.Manifest) bool {
	if s.Platform != "" && !strings.EqualFold(s.Platform, m.Platform) {
		return false
	}
	for k, v := range s.Annotations {
		if m.Annotations[k] != v {
			return false
		}
	}
	return true
}

func dateOf(m core.Manifest, f DateField) time.Time {
	if f == ByUpdated {
		return m.Updated
	}
	return m.Created
}

// sortByDate orders matches newest first by the given field, digest as tie-break.
func sortByDate(ms []match, f DateField) {
	slices.SortStableFunc(ms, func(a, b match) int {
		if c := dateOf(b.m, f).Compare(dateOf(a.m, f)); c != 0 {
			return c
		}
		return strings.Compare(string(a.m.Digest), string(b.m.Digest))
	})
}
