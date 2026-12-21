package policy

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// version is a parsed semantic version (https://semver.org), optionally "v"-prefixed.
type version struct {
	major, minor, patch int
	pre                 []string
}

// parseSemver parses MAJOR.MINOR.PATCH[-PRERELEASE][+BUILD]; build metadata is ignored.
func parseSemver(s string) (version, bool) {
	s = strings.TrimPrefix(s, "v")
	s, _, _ = strings.Cut(s, "+")
	core, pre, hasPre := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 || (hasPre && pre == "") {
		return version{}, false
	}
	var nums [3]int
	for i, p := range parts {
		n, ok := parseNumeric(p)
		if !ok {
			return version{}, false
		}
		nums[i] = n
	}
	v := version{major: nums[0], minor: nums[1], patch: nums[2]}
	if hasPre {
		v.pre = strings.Split(pre, ".")
		if slices.Contains(v.pre, "") {
			return version{}, false
		}
	}
	return v, true
}

// parseNumeric accepts non-negative integers without leading zeros.
func parseNumeric(p string) (int, bool) {
	if p == "" || (len(p) > 1 && p[0] == '0') {
		return 0, false
	}
	n, err := strconv.Atoi(p)
	return n, err == nil && n >= 0
}

// compare orders versions by semver precedence.
func (a version) compare(b version) int {
	for _, d := range []int{a.major - b.major, a.minor - b.minor, a.patch - b.patch} {
		if d != 0 {
			return sign(d)
		}
	}
	return comparePre(a.pre, b.pre)
}

// comparePre: a version without pre-release has higher precedence.
func comparePre(a, b []string) int {
	switch {
	case len(a) == 0 && len(b) == 0:
		return 0
	case len(a) == 0:
		return 1
	case len(b) == 0:
		return -1
	}
	for i := 0; i < min(len(a), len(b)); i++ {
		if c := compareIdent(a[i], b[i]); c != 0 {
			return c
		}
	}
	return sign(len(a) - len(b))
}

func compareIdent(a, b string) int {
	na, errA := strconv.Atoi(a)
	nb, errB := strconv.Atoi(b)
	switch {
	case errA == nil && errB == nil:
		return sign(na - nb)
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	}
	return strings.Compare(a, b)
}

func sign(d int) int {
	switch {
	case d < 0:
		return -1
	case d > 0:
		return 1
	}
	return 0
}

// semverTag is one candidate tag with its parsed version.
type semverTag struct {
	v   version
	tag string
	idx int
}

// selectSemver keeps the highest N versions per major (or major.minor).
func selectSemver(spec SemverSpec, filtered []match) []match {
	groups := map[string][]semverTag{}
	for i, mt := range filtered {
		for _, t := range candidateTags(mt) {
			v, ok := parseSemver(t)
			if !ok || (len(v.pre) > 0 && !spec.IncludePrerelease) {
				continue
			}
			key := semverGroup(spec, v)
			groups[key] = append(groups[key], semverTag{v: v, tag: t, idx: i})
		}
	}
	selected := map[int][]string{}
	for _, g := range groups {
		for _, st := range topVersions(g, max(spec.PerMajor, spec.PerMinor)) {
			selected[st.idx] = append(selected[st.idx], st.tag)
		}
	}
	return collectSelected(filtered, selected)
}

func candidateTags(mt match) []string {
	if len(mt.tags) > 0 {
		return mt.tags
	}
	return mt.m.TagNames()
}

func semverGroup(spec SemverSpec, v version) string {
	if spec.PerMinor > 0 {
		return fmt.Sprintf("%d.%d", v.major, v.minor)
	}
	return strconv.Itoa(v.major)
}

// topVersions returns the tags of the n highest distinct versions in g.
func topVersions(g []semverTag, n int) []semverTag {
	slices.SortStableFunc(g, func(a, b semverTag) int {
		if c := b.v.compare(a.v); c != 0 {
			return c
		}
		return strings.Compare(a.tag, b.tag)
	})
	var out []semverTag
	distinct := 0
	for i, st := range g {
		if i == 0 || st.v.compare(g[i-1].v) != 0 {
			distinct++
		}
		if distinct > n {
			break
		}
		out = append(out, st)
	}
	return out
}

// collectSelected returns the matches that own at least one selected tag.
func collectSelected(filtered []match, selected map[int][]string) []match {
	var out []match
	for i, mt := range filtered {
		tags, ok := selected[i]
		if !ok {
			continue
		}
		slices.Sort(tags)
		mt.tags = tags
		out = append(out, mt)
	}
	return out
}
