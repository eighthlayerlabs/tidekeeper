package policy

import (
	"slices"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// applyOperator narrows the filtered matches with the selector's operator.
// all is the full repository, needed by sizeQuota.
func applyOperator(s Selector, filtered []match, all []core.Manifest) []match {
	switch {
	case s.Newest != nil:
		sortByDate(filtered, s.OrderBy)
		return filtered[:min(*s.Newest, len(filtered))]
	case s.Oldest != nil:
		sortByDate(filtered, s.OrderBy)
		return filtered[max(len(filtered)-*s.Oldest, 0):]
	case s.Semver != nil:
		return selectSemver(*s.Semver, filtered)
	case s.Stream != nil:
		return selectStreams(*s.Stream, s.OrderBy, filtered)
	case s.SizeQuota != nil:
		return selectOverQuota(*s.SizeQuota, filtered, all)
	case s.Duplicates != nil:
		return selectDuplicates(*s.Duplicates, filtered)
	default:
		return filtered
	}
}

// selectStreams keeps the newest N manifests of each stream. A manifest's
// stream is the first capture group of the first tag (sorted) that matches.
func selectStreams(st compiledStream, by DateField, filtered []match) []match {
	groups := map[string][]match{}
	var names []string
	for _, mt := range filtered {
		name, ok := streamOf(st, mt.m)
		if !ok {
			continue
		}
		if _, seen := groups[name]; !seen {
			names = append(names, name)
		}
		groups[name] = append(groups[name], mt)
	}
	slices.Sort(names)
	var out []match
	for _, n := range names {
		g := groups[n]
		sortByDate(g, by)
		out = append(out, g[:min(st.newest, len(g))]...)
	}
	return out
}

func streamOf(st compiledStream, m core.Manifest) (string, bool) {
	for _, t := range m.TagNames() {
		if sub := st.re.FindStringSubmatch(t); len(sub) > 1 {
			return sub[1], true
		}
	}
	return "", false
}

// selectOverQuota picks the oldest filtered manifests until the repository's
// total size falls to the quota or below.
func selectOverQuota(quota int64, filtered []match, all []core.Manifest) []match {
	var total int64
	for _, m := range all {
		total += m.SizeBytes
	}
	sortByDate(filtered, ByCreated)
	var out []match
	for i := len(filtered) - 1; i >= 0 && total > quota; i-- {
		out = append(out, filtered[i])
		total -= filtered[i].m.SizeBytes
	}
	return out
}

// selectDuplicates keeps one tag per manifest (newest or oldest by the chosen
// timestamp, name as tie-break) and proposes removing the others.
func selectDuplicates(d DuplicatesSpec, filtered []match) []match {
	var out []match
	for _, mt := range filtered {
		if len(mt.m.Tags) < 2 {
			continue
		}
		tags := slices.Clone(mt.m.Tags)
		slices.SortStableFunc(tags, func(a, b core.Tag) int { return compareTags(a, b, d.By) })
		keep := 0
		if d.Keep == "newest" {
			keep = len(tags) - 1
		}
		for i, t := range tags {
			if i != keep {
				mt.dupTags = append(mt.dupTags, t.Name)
			}
		}
		slices.Sort(mt.dupTags)
		out = append(out, mt)
	}
	return out
}

// compareTags orders tags oldest first by the given timestamp, then by name.
func compareTags(a, b core.Tag, by string) int {
	ta, tb := a.Created, b.Created
	if by == string(ByUpdated) {
		ta, tb = a.Updated, b.Updated
	}
	if c := ta.Compare(tb); c != 0 {
		return c
	}
	return strings.Compare(a.Name, b.Name)
}
