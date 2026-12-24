package policy

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// FieldError locates a configuration problem by path, e.g. "rules[2].keep.tagRegex".
type FieldError struct {
	Path string
	Err  error
}

func (e *FieldError) Error() string { return e.Path + ": " + e.Err.Error() }
func (e *FieldError) Unwrap() error { return e.Err }

func fieldErr(path, format string, a ...any) error {
	return &FieldError{Path: path, Err: fmt.Errorf(format, a...)}
}

// Compile expands legacy strategies and compiles every rule. path is the
// configuration path of the rules list (e.g. "registries[0].rules").
func Compile(specs []RuleSpec, path string) ([]Rule, error) {
	expanded, err := Expand(specs, path)
	if err != nil {
		return nil, err
	}
	rules := make([]Rule, 0, len(expanded))
	var errs []error
	for _, e := range expanded {
		// Unnamed rules are named after their position in the configuration.
		r, err := compileRule(e.spec, e.path, e.index)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		rules = append(rules, r)
	}
	return rules, errors.Join(errs...)
}

// compileRule validates that exactly one action is set and compiles its selector.
func compileRule(spec RuleSpec, path string, index int) (Rule, error) {
	id := spec.ID
	if id == "" {
		id = fmt.Sprintf("rules[%d]", index)
	}
	switch {
	case spec.Keep != nil && spec.Delete == nil:
		sel, err := compileSelector(*spec.Keep, ActionKeep, path+".keep")
		return Rule{ID: id, Action: ActionKeep, Sel: sel}, err
	case spec.Delete != nil && spec.Keep == nil:
		sel, err := compileSelector(*spec.Delete, ActionDelete, path+".delete")
		return Rule{ID: id, Action: ActionDelete, Sel: sel}, err
	default:
		return Rule{}, fieldErr(path, "exactly one of keep, delete or strategy must be set")
	}
}

// compileSelector compiles each criterion group and requires at least one criterion.
func compileSelector(s SelectorSpec, action Action, path string) (Selector, error) {
	var sel Selector
	sel.All = s.All
	sel.Untagged = s.Untagged
	sel.Platform = s.Platform
	sel.Annotations = s.Annotations
	sel.OrphanReferrers = s.OrphanReferrers
	if s.OrphanReferrers && action != ActionDelete {
		return sel, fieldErr(path+".orphanReferrers", "orphanReferrers is only valid inside delete")
	}
	errs := []error{
		compileTags(&sel, s, path),
		compileDates(&sel, s, path),
		compileSizes(&sel, s, path),
		compileCounts(&sel, s, action, path),
		compileOperators(&sel, s, action, path),
	}
	if err := errors.Join(errs...); err != nil {
		return sel, err
	}
	if !sel.hasAnyCriterion() {
		return sel, fieldErr(path, "selector has no criteria (use all: true to select everything)")
	}
	return sel, nil
}

// compileTags compiles tag-name criteria.
func compileTags(sel *Selector, s SelectorSpec, path string) error {
	if len(s.Tags) > 0 {
		sel.Tags = make(map[string]bool, len(s.Tags))
		for i, t := range s.Tags {
			if t == "" {
				return fieldErr(fmt.Sprintf("%s.tags[%d]", path, i), "empty tag")
			}
			sel.Tags[t] = true
		}
	}
	sel.TagPrefix, sel.TagSuffix = s.TagPrefix, s.TagSuffix
	if s.TagRegex != "" {
		re, err := regexp.Compile(s.TagRegex)
		if err != nil {
			return fieldErr(path+".tagRegex", "invalid regex: %v", err)
		}
		sel.TagRegex = re
	}
	return checkUntagged(s, path)
}

// checkUntagged rejects untagged combined with tag criteria (it could never match).
func checkUntagged(s SelectorSpec, path string) error {
	if s.Untagged && (len(s.Tags) > 0 || s.TagPrefix != "" || s.TagSuffix != "" || s.TagRegex != "") {
		return fieldErr(path+".untagged", "untagged cannot be combined with tag criteria")
	}
	return nil
}

// compileDates compiles age and date-bound criteria.
func compileDates(sel *Selector, s SelectorSpec, path string) error {
	var errs []error
	sel.AgeBy = ByCreated
	if s.AgeBy != "" {
		f, err := parseDateField(s.AgeBy, path+".ageBy")
		errs = append(errs, err)
		sel.AgeBy = f
	}
	errs = append(errs, compileAge(sel, s, path), compileNotPulled(sel, s, path))
	bounds := []struct {
		raw  string
		dst  **time.Time
		name string
	}{
		{s.CreatedBefore, &sel.CreatedBefore, "createdBefore"},
		{s.CreatedAfter, &sel.CreatedAfter, "createdAfter"},
		{s.UpdatedBefore, &sel.UpdatedBefore, "updatedBefore"},
		{s.UpdatedAfter, &sel.UpdatedAfter, "updatedAfter"},
	}
	for _, b := range bounds {
		errs = append(errs, parseBound(b.raw, b.dst, path+"."+b.name))
	}
	return errors.Join(errs...)
}

// compileAge compiles olderThanDays / olderThan (mutually exclusive).
func compileAge(sel *Selector, s SelectorSpec, path string) error {
	if s.OlderThanDays != nil && s.OlderThan != "" {
		return fieldErr(path, "olderThanDays and olderThan are mutually exclusive")
	}
	if s.OlderThanDays != nil {
		if *s.OlderThanDays < 0 {
			return fieldErr(path+".olderThanDays", "must be >= 0")
		}
		d := time.Duration(*s.OlderThanDays) * 24 * time.Hour
		sel.OlderThan = &d
	}
	if s.OlderThan != "" {
		d, err := units.ParseDuration(s.OlderThan)
		if err != nil {
			return fieldErr(path+".olderThan", "%v", err)
		}
		sel.OlderThan = &d
	}
	return nil
}

// compileNotPulled compiles notPulledSinceDays.
func compileNotPulled(sel *Selector, s SelectorSpec, path string) error {
	if s.NotPulledSinceDays == nil {
		return nil
	}
	if *s.NotPulledSinceDays < 0 {
		return fieldErr(path+".notPulledSinceDays", "must be >= 0")
	}
	d := time.Duration(*s.NotPulledSinceDays) * 24 * time.Hour
	sel.NotPulledFor = &d
	return nil
}

// parseBound parses an RFC 3339 date (or a plain YYYY-MM-DD date at 00:00 UTC).
func parseBound(raw string, dst **time.Time, path string) error {
	if raw == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, raw); err == nil {
			t = t.UTC()
			*dst = &t
			return nil
		}
	}
	return fieldErr(path, "invalid date %q (want RFC 3339 or YYYY-MM-DD)", raw)
}

func parseDateField(raw, path string) (DateField, error) {
	switch DateField(raw) {
	case ByCreated, ByUpdated:
		return DateField(raw), nil
	}
	return ByCreated, fieldErr(path, "must be created or updated, got %q", raw)
}

// compileSizes compiles largerThan / smallerThan / sizeQuota.
func compileSizes(sel *Selector, s SelectorSpec, path string) error {
	var errs []error
	for _, f := range []struct {
		raw  string
		dst  **int64
		name string
	}{
		{s.LargerThan, &sel.LargerThan, "largerThan"},
		{s.SmallerThan, &sel.SmallerThan, "smallerThan"},
		{s.SizeQuota, &sel.SizeQuota, "sizeQuota"},
	} {
		if f.raw == "" {
			continue
		}
		v, err := units.ParseSize(f.raw)
		if err != nil {
			errs = append(errs, fieldErr(path+"."+f.name, "%v", err))
			continue
		}
		*f.dst = &v
	}
	return errors.Join(errs...)
}
