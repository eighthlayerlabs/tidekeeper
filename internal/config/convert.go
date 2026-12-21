package config

import (
	"fmt"
	"path"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// ToDecision compiles the effective settings of a repository into the form the
// decision engine uses. rulesPath locates errors in the file.
func ToDecision(eff Effective, protectedRefs []string, repo, rulesPath string) (decision.Settings, error) {
	s := eff.Settings
	rules, err := policy.Compile(*s.Rules, rulesPath)
	if err != nil {
		return decision.Settings{}, err
	}
	if err := checkOptIns(rules, s, rulesPath); err != nil {
		return decision.Settings{}, err
	}
	g, err := toSafeguards(*s.Safeguards)
	if err != nil {
		return decision.Settings{}, err
	}
	refs, all := referencesFor(protectedRefs, repo)
	return decision.Settings{
		Rules: rules, ProtectInUse: *s.ProtectInUse, ProtectedTags: *s.ProtectedTags, ProtectedReferences: refs,
		ProtectRepository: all, UntagSurplusTags: *s.UntagSurplusTags, ArtifactTypes: *s.ArtifactTypes, Safeguards: g,
	}, nil
}

// checkOptIns requires allowDeleteAll for "delete everything" rules and
// allowDeleteAllByTags for delete rules bounded only by tag names.
func checkOptIns(rules []policy.Rule, s Settings, rulesPath string) error {
	for _, r := range rules {
		if r.Action != policy.ActionDelete {
			continue
		}
		if r.Sel.DeletesEverything() && !*s.AllowDeleteAll {
			return &policy.FieldError{Path: rulesPath, Err: fmt.Errorf("rule %s deletes every image; set allowDeleteAll: true to opt in", r.ID)}
		}
		if r.Sel.DeletesByTagsOnly() && !*s.AllowDeleteAllByTags {
			return &policy.FieldError{Path: rulesPath, Err: fmt.Errorf("rule %s deletes every image with matching tags without any age, count or size bound; set allowDeleteAllByTags: true to opt in", r.ID)}
		}
	}
	return nil
}

func toSafeguards(g SafeguardsSpec) (decision.Safeguards, error) {
	age, err := units.ParseDuration(*g.MinAge)
	if err != nil {
		return decision.Safeguards{}, fmt.Errorf("safeguards.minAge: %w", err)
	}
	return decision.Safeguards{MinKeep: *g.MinKeep, MinAge: age, MaxDeletePercent: *g.MaxDeletePercent, ProtectLastN: *g.ProtectLastN}, nil
}

// referencesFor extracts the references that apply to repo. Entries are
// "repo:tag", "repo@digest" or a repository glob (protects the whole repository).
func referencesFor(entries []string, repo string) ([]string, bool) {
	var refs []string
	for _, e := range entries {
		name, ref, isRef := SplitProtectedRef(e)
		ok, err := path.Match(name, repo)
		if err != nil || !ok {
			continue
		}
		if !isRef {
			return nil, true
		}
		refs = append(refs, ref)
	}
	return refs, false
}

// SplitProtectedRef splits "repo@digest" or "repo:tag"; a bare name is a pattern.
func SplitProtectedRef(e string) (string, string, bool) {
	if name, digest, ok := strings.Cut(e, "@"); ok {
		return name, digest, true
	}
	if i := strings.LastIndexByte(e, ':'); i > strings.LastIndexByte(e, '/') {
		return e[:i], e[i+1:], true
	}
	return e, "", false
}
