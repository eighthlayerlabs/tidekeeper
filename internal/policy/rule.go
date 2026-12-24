package policy

import (
	"regexp"
	"slices"
	"time"
)

// Action is what a rule votes for the manifests it selects.
type Action string

// Rule actions.
const (
	ActionKeep   Action = "keep"
	ActionDelete Action = "delete"
)

// DateField selects which manifest timestamp a criterion uses.
type DateField string

// Date fields.
const (
	ByCreated DateField = "created"
	ByUpdated DateField = "updated"
)

// Rule is a compiled, validated RuleSpec.
type Rule struct {
	ID     string
	Action Action
	Sel    Selector
}

// Selector is a compiled SelectorSpec. Nil pointers mean "criterion not set".
type Selector struct {
	All bool

	Tags      map[string]bool
	TagPrefix string
	TagSuffix string
	TagRegex  *regexp.Regexp
	Untagged  bool

	OlderThan     *time.Duration
	AgeBy         DateField
	CreatedBefore *time.Time
	CreatedAfter  *time.Time
	UpdatedBefore *time.Time
	UpdatedAfter  *time.Time

	LargerThan  *int64
	SmallerThan *int64

	NotPulledFor *time.Duration

	Platform    string
	Annotations map[string]string

	Newest  *int
	Oldest  *int
	OrderBy DateField

	Semver     *SemverSpec
	Stream     *compiledStream
	SizeQuota  *int64
	Duplicates *DuplicatesSpec

	OrphanReferrers bool
}

type compiledStream struct {
	re     *regexp.Regexp
	newest int
}

// hasTagCriteria reports whether the selector filters by tag names.
func (s Selector) hasTagCriteria() bool {
	return len(s.Tags) > 0 || s.TagPrefix != "" || s.TagSuffix != "" || s.TagRegex != nil
}

// matchTag reports whether one tag name satisfies every tag criterion.
func (s Selector) matchTag(name string) bool {
	if len(s.Tags) > 0 && !s.Tags[name] {
		return false
	}
	if s.TagPrefix != "" && !hasPrefix(name, s.TagPrefix) {
		return false
	}
	if s.TagSuffix != "" && !hasSuffix(name, s.TagSuffix) {
		return false
	}
	return s.TagRegex == nil || s.TagRegex.MatchString(name)
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }
func hasSuffix(s, p string) bool { return len(s) >= len(p) && s[len(s)-len(p):] == p }

// DeletesEverything reports a selector that matches every manifest with no
// bound at all (`all: true` alone). Such delete rules need allowDeleteAll.
func (s Selector) DeletesEverything() bool {
	return s.All && !s.hasBound() && !s.hasTagCriteria() && !s.Untagged
}

// DeletesByTagsOnly reports a selector bounded only by tag names. Such delete
// rules need allowDeleteAllByTags.
func (s Selector) DeletesByTagsOnly() bool {
	return s.hasTagCriteria() && !s.hasBound()
}

// hasBound reports any criterion other than tags and `all` that limits a selection.
func (s Selector) hasBound() bool {
	return slices.Contains([]bool{
		s.OlderThan != nil, s.CreatedBefore != nil, s.CreatedAfter != nil, s.UpdatedBefore != nil,
		s.UpdatedAfter != nil, s.LargerThan != nil, s.SmallerThan != nil, s.NotPulledFor != nil,
		s.Platform != "", len(s.Annotations) > 0, s.Newest != nil, s.Oldest != nil, s.Semver != nil,
		s.Stream != nil, s.SizeQuota != nil, s.Duplicates != nil, s.OrphanReferrers,
	}, true)
}

// IsTagsOnly reports a selector bounded only by tag names (no other filter or
// operator): such a keep rule protects every matching tag unconditionally.
func (s Selector) IsTagsOnly() bool {
	return s.hasTagCriteria() && !s.hasBound() && !s.All && !s.Untagged
}

// IsKeepEverything reports a selector that matches every manifest (`all` alone).
func (s Selector) IsKeepEverything() bool { return s.DeletesEverything() }
