package policy

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// expandedSpec is a rule spec after legacy expansion, with its config path.
type expandedSpec struct {
	spec  RuleSpec
	path  string
	index int // position in the configuration's rules list (before expansion)
}

// Expand replaces every legacy `strategy:` entry with equivalent rules.
// A save_* strategy keeps what it selects and deletes everything else, so it
// expands to [keep: <selector>, delete: {all: true}] and therefore needs the
// deleteAll opt-in, exactly like an explicit delete-all rule.
func Expand(specs []RuleSpec, path string) ([]expandedSpec, error) {
	var out []expandedSpec
	for i, s := range specs {
		p := fmt.Sprintf("%s[%d]", path, i)
		if s.Strategy == "" {
			out = append(out, expandedSpec{spec: s, path: p, index: i})
			continue
		}
		if s.Keep != nil || s.Delete != nil {
			return nil, fieldErr(p, "strategy cannot be combined with keep or delete")
		}
		rules, err := expandStrategy(s, p)
		if err != nil {
			return nil, err
		}
		for _, r := range rules {
			out = append(out, expandedSpec{spec: r, path: p, index: i})
		}
	}
	return out, nil
}

// expandStrategy translates one legacy strategy into rule specs.
func expandStrategy(s RuleSpec, path string) ([]RuleSpec, error) {
	name := s.Strategy
	keep, ok := strings.CutPrefix(name, "save_")
	family := keep
	if !ok {
		var isDelete bool
		family, isDelete = strings.CutPrefix(name, "delete_")
		if !isDelete {
			return nil, unknownStrategy(name, path)
		}
	}
	p := params{raw: s.Params, path: path + ".params", strategy: name}
	sel, err := legacySelector(family, ok, &p, path)
	if err != nil {
		return nil, err
	}
	if err := p.unused(); err != nil {
		return nil, err
	}
	return legacyRules(s.ID, name, ok, family, sel), nil
}

// legacyRules builds the rule list for a translated selector.
func legacyRules(id, name string, isSave bool, family string, sel SelectorSpec) []RuleSpec {
	if id == "" {
		id = name
	}
	switch {
	case sel.Duplicates != nil:
		return []RuleSpec{{ID: id, Delete: &sel}}
	case family == "all":
		if isSave {
			return []RuleSpec{{ID: id, Keep: &sel}}
		}
		return []RuleSpec{{ID: id, Delete: &sel}}
	case isSave:
		return []RuleSpec{{ID: id, Keep: &sel}, {ID: id + "/rest", Delete: &SelectorSpec{All: true}}}
	default:
		return []RuleSpec{{ID: id, Delete: &sel}}
	}
}

// legacySelector maps a strategy family to a selector.
func legacySelector(family string, isSave bool, p *params, path string) (SelectorSpec, error) {
	if dup, ok := legacyDuplicates[family]; ok {
		d := duplicatesFor(dup, isSave)
		return SelectorSpec{Duplicates: &d}, nil
	}
	build, ok := legacyFamilies[family]
	if !ok {
		return SelectorSpec{}, unknownStrategy(p.strategy, path)
	}
	return build(p)
}

// legacyDuplicates names which tags a duplicates family talks about.
var legacyDuplicates = map[string]DuplicatesSpec{
	"oldest_duplicates_by_created_on":      {Keep: "oldest", By: "created"},
	"oldest_duplicates_by_last_updated_on": {Keep: "oldest", By: "updated"},
	"newest_duplicates_by_created_on":      {Keep: "newest", By: "created"},
	"newest_duplicates_by_last_updated_on": {Keep: "newest", By: "updated"},
}

// duplicatesFor resolves the tag to keep: save_<x>_duplicates keeps the x tag,
// delete_<x>_duplicates removes the x tags and keeps the opposite one. Getting
// this wrong was legacy bug 1 (wrong function for one variant).
func duplicatesFor(d DuplicatesSpec, isSave bool) DuplicatesSpec {
	if isSave {
		return d
	}
	if d.Keep == "oldest" {
		d.Keep = "newest"
	} else {
		d.Keep = "oldest"
	}
	return d
}

var legacyFamilies = map[string]func(*params) (SelectorSpec, error){
	"all": func(*params) (SelectorSpec, error) { return SelectorSpec{All: true}, nil },
	"by_tags": func(p *params) (SelectorSpec, error) {
		t, err := p.strings("tagsAffected", "tags")
		return SelectorSpec{Tags: t}, err
	},
	"by_tags_regex": func(p *params) (SelectorSpec, error) {
		return p.tagPattern("tagRegex", legacyRegexAny, func(v string) SelectorSpec { return SelectorSpec{TagRegex: v} })
	},
	"by_tags_with_prefix": func(p *params) (SelectorSpec, error) {
		return p.tagPattern("tagPrefix", legacyPrefixAny, func(v string) SelectorSpec { return SelectorSpec{TagPrefix: v} })
	},
	"by_tags_with_suffix": func(p *params) (SelectorSpec, error) {
		return p.tagPattern("tagSuffix", legacySuffixAny, func(v string) SelectorSpec { return SelectorSpec{TagSuffix: v} })
	},
	"after_date_created_on": func(p *params) (SelectorSpec, error) {
		v, err := p.date("afterDateCreatedOn")
		return SelectorSpec{CreatedAfter: v}, err
	},
	"after_date_last_updated_on": func(p *params) (SelectorSpec, error) {
		v, err := p.date("afterDateLastUpdatedOn")
		return SelectorSpec{UpdatedAfter: v}, err
	},
	"before_date_created_on": func(p *params) (SelectorSpec, error) {
		v, err := p.date("beforeDateCreatedOn")
		return SelectorSpec{CreatedBefore: v}, err
	},
	"before_date_last_updated_on": func(p *params) (SelectorSpec, error) {
		v, err := p.date("beforeDateLastUpdatedOn")
		return SelectorSpec{UpdatedBefore: v}, err
	},
	"larger_than": func(p *params) (SelectorSpec, error) {
		v, err := p.mib("largerThanMB")
		return SelectorSpec{LargerThan: v}, err
	},
	"large_than": func(p *params) (SelectorSpec, error) {
		v, err := p.mib("largerThanMB")
		return SelectorSpec{LargerThan: v}, err
	},
	"smaller_than": func(p *params) (SelectorSpec, error) {
		v, err := p.mib("smallerThanMB")
		return SelectorSpec{SmallerThan: v}, err
	},
	"small_than": func(p *params) (SelectorSpec, error) {
		v, err := p.mib("smallerThanMB")
		return SelectorSpec{SmallerThan: v}, err
	},
	"newest_by_quantity": func(p *params) (SelectorSpec, error) {
		v, err := p.integer("keepLast", "retention")
		return SelectorSpec{Newest: &v}, err
	},
	"oldest_by_quantity": func(p *params) (SelectorSpec, error) {
		v, err := p.integer("keepOldest", "retention")
		return SelectorSpec{Oldest: &v}, err
	},
	"by_retention": func(p *params) (SelectorSpec, error) {
		v, err := p.integer("retention", "keepLast")
		return SelectorSpec{Newest: &v}, err
	},
	"by_retention_by_tags": func(p *params) (SelectorSpec, error) {
		n, err := p.integer("retention", "keepLast")
		if err != nil {
			return SelectorSpec{}, err
		}
		t, err := p.strings("tagsAffected", "tags", "tags_afected")
		return SelectorSpec{Tags: t, Newest: &n}, err
	},
}

func unknownStrategy(name, path string) error {
	known := make([]string, 0, len(legacyFamilies)+len(legacyDuplicates))
	for k := range legacyFamilies {
		known = append(known, k)
	}
	for k := range legacyDuplicates {
		known = append(known, k)
	}
	slices.Sort(known)
	return fieldErr(path+".strategy", "unknown strategy %q (save_<x> or delete_<x>, x in: %s)", name, strings.Join(known, ", "))
}

// legacyDateLayouts accepts RFC 3339 (go/ policies), the compact form used by
// rr/ and a plain date.
var legacyDateLayouts = []string{time.RFC3339, "20060102T150405Z", "2006-01-02"}
