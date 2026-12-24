package policy

import (
	"errors"
	"regexp"
	"slices"
)

// compileCounts compiles newest/oldest and their action-specific aliases.
func compileCounts(sel *Selector, s SelectorSpec, action Action, path string) error {
	type count struct {
		v      *int
		name   string
		oldest bool
		only   Action
	}
	counts := []count{
		{s.Newest, "newest", false, ""},
		{s.Oldest, "oldest", true, ""},
		{s.KeepLast, "keepLast", false, ActionKeep},
		{s.KeepOldest, "keepOldest", true, ActionKeep},
		{s.DeleteNewest, "deleteNewest", false, ActionDelete},
		{s.DeleteOldest, "deleteOldest", true, ActionDelete},
	}
	set := 0
	for _, c := range counts {
		if c.v == nil {
			continue
		}
		set++
		if err := checkCount(c.v, c.name, c.only, action, path); err != nil {
			return err
		}
		n := *c.v
		if c.oldest {
			sel.Oldest = &n
		} else {
			sel.Newest = &n
		}
	}
	if set > 1 {
		return fieldErr(path, "only one of newest, oldest, keepLast, keepOldest, deleteNewest, deleteOldest may be set")
	}
	return compileOrderBy(sel, s, path)
}

// checkCount validates one count field against its action.
func checkCount(v *int, name string, only, action Action, path string) error {
	if *v < 0 {
		return fieldErr(path+"."+name, "must be >= 0")
	}
	if only != "" && only != action {
		return fieldErr(path+"."+name, "only valid in a %s rule", only)
	}
	return nil
}

func compileOrderBy(sel *Selector, s SelectorSpec, path string) error {
	sel.OrderBy = ByCreated
	if s.OrderBy == "" {
		return nil
	}
	f, err := parseDateField(s.OrderBy, path+".orderBy")
	sel.OrderBy = f
	return err
}

// compileOperators compiles semverKeep, perStream and duplicates, and checks
// that at most one selection operator is used.
func compileOperators(sel *Selector, s SelectorSpec, action Action, path string) error {
	errs := []error{
		compileSemver(sel, s, path),
		compileStream(sel, s, path),
		compileDuplicates(sel, s, action, path),
	}
	if s.SizeQuota != "" && action != ActionDelete {
		errs = append(errs, fieldErr(path+".sizeQuota", "only valid in a delete rule"))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if n := countOperators(s); n > 1 {
		return fieldErr(path, "use at most one selection operator (count, semverKeep, perStream, sizeQuota, duplicates)")
	}
	return nil
}

func countOperators(s SelectorSpec) int {
	n := 0
	for _, set := range []bool{
		s.Newest != nil || s.Oldest != nil || s.KeepLast != nil || s.KeepOldest != nil || s.DeleteNewest != nil || s.DeleteOldest != nil,
		s.SemverKeep != nil, s.PerStream != nil, s.SizeQuota != "", s.Duplicates != nil,
	} {
		if set {
			n++
		}
	}
	return n
}

func compileSemver(sel *Selector, s SelectorSpec, path string) error {
	if s.SemverKeep == nil {
		return nil
	}
	sv := *s.SemverKeep
	if (sv.PerMajor > 0) == (sv.PerMinor > 0) {
		return fieldErr(path+".semverKeep", "set exactly one of perMajor or perMinor (> 0)")
	}
	sel.Semver = &sv
	return nil
}

func compileStream(sel *Selector, s SelectorSpec, path string) error {
	if s.PerStream == nil {
		return nil
	}
	re, err := regexp.Compile(s.PerStream.Regex)
	if err != nil {
		return fieldErr(path+".perStream.regex", "invalid regex: %v", err)
	}
	if re.NumSubexp() < 1 {
		return fieldErr(path+".perStream.regex", "needs a capture group that names the stream")
	}
	if s.PerStream.Newest < 1 {
		return fieldErr(path+".perStream.newest", "must be >= 1")
	}
	sel.Stream = &compiledStream{re: re, newest: s.PerStream.Newest}
	return nil
}

func compileDuplicates(sel *Selector, s SelectorSpec, action Action, path string) error {
	if s.Duplicates == nil {
		return nil
	}
	d := *s.Duplicates
	if action != ActionDelete {
		return fieldErr(path+".duplicates", "only valid in a delete rule (it removes surplus tags)")
	}
	if d.Keep != "newest" && d.Keep != "oldest" {
		return fieldErr(path+".duplicates.keep", "must be newest or oldest")
	}
	if _, err := parseDateField(d.By, path+".duplicates.by"); err != nil {
		return err
	}
	sel.Duplicates = &d
	return nil
}

// hasAnyCriterion reports whether at least one filter or operator is set.
func (s Selector) hasAnyCriterion() bool {
	set := []bool{
		s.All, s.hasTagCriteria(), s.Untagged, s.OlderThan != nil,
		s.CreatedBefore != nil, s.CreatedAfter != nil, s.UpdatedBefore != nil, s.UpdatedAfter != nil,
		s.LargerThan != nil, s.SmallerThan != nil, s.NotPulledFor != nil, s.Platform != "",
		len(s.Annotations) > 0, s.Newest != nil, s.Oldest != nil, s.Semver != nil,
		s.Stream != nil, s.SizeQuota != nil, s.Duplicates != nil, s.OrphanReferrers,
	}
	return slices.Contains(set, true)
}
