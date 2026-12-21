package validate

import (
	"fmt"
	"path"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
)

// staticRuleChecks is the static incompatibility analysis of ADR 0008: what
// can be proven from the rules alone, without images.
func staticRuleChecks(ds decision.Settings, rulesPath string, c *collector) {
	var keeps, deletes []policy.Rule
	for _, r := range ds.Rules {
		if r.Action == policy.ActionKeep {
			keeps = append(keeps, r)
		} else {
			deletes = append(deletes, r)
		}
	}
	for _, d := range deletes {
		checkProtectedVsDeleted(d, ds.ProtectedTags, rulesPath, c)
		for _, k := range keeps {
			checkKeepVsDelete(k, d, rulesPath, c)
		}
	}
}

// checkProtectedVsDeleted: a tag both protected and explicitly deleted is a contradiction.
func checkProtectedVsDeleted(d policy.Rule, protected []string, rulesPath string, c *collector) {
	for tag := range d.Sel.Tags {
		for _, p := range protected {
			if ok, _ := path.Match(p, tag); ok {
				c.fail("rule-conflict", rulesPath, fmt.Sprintf("rule %s explicitly deletes tag %q, which protectedTags pattern %q protects", d.ID, tag, p))
			}
		}
	}
}

// checkKeepVsDelete reports delete rules a keep rule makes dead or overlaps.
func checkKeepVsDelete(k, d policy.Rule, rulesPath string, c *collector) {
	switch {
	case k.Sel.IsKeepEverything():
		c.warn("rule-dead", rulesPath, fmt.Sprintf("rule %s can never delete anything: rule %s keeps every image", d.ID, k.ID))
	case k.Sel.IsTagsOnly() && covers(k.Sel, d.Sel):
		c.warn("rule-dead", rulesPath, fmt.Sprintf("rule %s can never delete anything: every tag it selects is kept by rule %s", d.ID, k.ID))
	case prefixesOverlap(k.Sel, d.Sel):
		c.warn("rule-overlap", rulesPath, fmt.Sprintf("rules %s and %s overlap on tags starting with %q; keep wins there", d.ID, k.ID, longer(k.Sel.TagPrefix, d.Sel.TagPrefix)))
	}
}

// covers reports whether every tag the delete selector can match is matched by
// the keep selector (only decidable for exact tags and prefixes/suffixes).
func covers(keep, del policy.Selector) bool {
	switch {
	case del.TagRegex != nil:
		return false // regexes cannot be compared statically
	case len(del.Tags) > 0:
		return coversExact(keep, del)
	case del.TagPrefix != "":
		return onlyPrefix(keep) && strings.HasPrefix(del.TagPrefix, keep.TagPrefix)
	case del.TagSuffix != "":
		return onlySuffix(keep) && strings.HasSuffix(del.TagSuffix, keep.TagSuffix)
	}
	return false
}

// coversExact: every explicitly deleted tag is kept.
func coversExact(keep, del policy.Selector) bool {
	for t := range del.Tags {
		if !keepMatchesLiteral(keep, t) {
			return false
		}
	}
	return true
}

func onlyPrefix(s policy.Selector) bool {
	return s.TagPrefix != "" && len(s.Tags) == 0 && s.TagRegex == nil && s.TagSuffix == ""
}

func onlySuffix(s policy.Selector) bool {
	return s.TagSuffix != "" && len(s.Tags) == 0 && s.TagRegex == nil && s.TagPrefix == ""
}

// keepMatchesLiteral evaluates the keep selector's tag criteria on one name.
func keepMatchesLiteral(keep policy.Selector, tag string) bool {
	if len(keep.Tags) > 0 && !keep.Tags[tag] {
		return false
	}
	if keep.TagPrefix != "" && !strings.HasPrefix(tag, keep.TagPrefix) {
		return false
	}
	if keep.TagSuffix != "" && !strings.HasSuffix(tag, keep.TagSuffix) {
		return false
	}
	return keep.TagRegex == nil || keep.TagRegex.MatchString(tag)
}

func prefixesOverlap(k, d policy.Selector) bool {
	if k.TagPrefix == "" || d.TagPrefix == "" {
		return false
	}
	return strings.HasPrefix(k.TagPrefix, d.TagPrefix) || strings.HasPrefix(d.TagPrefix, k.TagPrefix)
}

func longer(a, b string) string {
	if len(a) >= len(b) {
		return a
	}
	return b
}
