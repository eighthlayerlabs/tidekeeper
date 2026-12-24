package policy

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Describe renders a compiled rule as a short human-readable sentence, e.g.
// "delete: olderThan=720h0m0s" or "keep: tagPrefix=v, newest=3".
func Describe(r Rule) string {
	return string(r.Action) + ": " + strings.Join(criteria(r.Sel), ", ")
}

// criteria lists the criteria that are set, in a stable order.
func criteria(s Selector) []string {
	var c []string
	add := func(cond bool, format string, a ...any) {
		if cond {
			c = append(c, fmt.Sprintf(format, a...))
		}
	}
	add(s.All, "all")
	add(len(s.Tags) > 0, "tags=%s", sortedKeys(s.Tags))
	add(s.TagPrefix != "", "tagPrefix=%s", s.TagPrefix)
	add(s.TagSuffix != "", "tagSuffix=%s", s.TagSuffix)
	add(s.TagRegex != nil, "tagRegex=%v", s.TagRegex)
	add(s.Untagged, "untagged")
	add(s.OrphanReferrers, "orphanReferrers")
	add(s.OlderThan != nil, "olderThan=%v by %s", deref(s.OlderThan), s.AgeBy)
	add(s.CreatedBefore != nil, "createdBefore=%s", boundOf(s.CreatedBefore))
	add(s.CreatedAfter != nil, "createdAfter=%s", boundOf(s.CreatedAfter))
	add(s.UpdatedBefore != nil, "updatedBefore=%s", boundOf(s.UpdatedBefore))
	add(s.UpdatedAfter != nil, "updatedAfter=%s", boundOf(s.UpdatedAfter))
	add(s.NotPulledFor != nil, "notPulledFor=%v", deref(s.NotPulledFor))
	add(s.LargerThan != nil, "largerThan=%dB", deref(s.LargerThan))
	add(s.SmallerThan != nil, "smallerThan=%dB", deref(s.SmallerThan))
	add(s.Newest != nil, "newest=%d by %s", deref(s.Newest), s.OrderBy)
	add(s.Oldest != nil, "oldest=%d by %s", deref(s.Oldest), s.OrderBy)
	add(s.Semver != nil, "semverKeep=%+v", deref(s.Semver))
	add(s.Stream != nil, "perStream=%s", describeStream(s.Stream))
	add(s.SizeQuota != nil, "sizeQuota=%dB", deref(s.SizeQuota))
	add(s.Duplicates != nil, "duplicates=%+v", deref(s.Duplicates))
	add(s.Platform != "", "platform=%s", s.Platform)
	add(len(s.Annotations) > 0, "annotations=%v", s.Annotations)
	return c
}

func sortedKeys(m map[string]bool) string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, "|")
}

// deref returns the zero value for nil so Describe never panics.
func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func boundOf(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func describeStream(s *compiledStream) string {
	if s == nil {
		return ""
	}
	return fmt.Sprintf("%s newest %d", s.re, s.newest)
}
