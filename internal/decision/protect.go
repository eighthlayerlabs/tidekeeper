package decision

import (
	"path"
	"slices"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// applyProtections enforces the hard protections. They can only turn a
// removal into a non-removal, never the reverse.
func applyProtections(in Input, ws []*work) {
	unresolved := in.Usage != nil && len(in.Usage.Unresolved(in.Registry, in.Repository)) > 0
	incomplete := in.Usage != nil && len(in.Usage.Incomplete()) > 0
	for _, w := range ws {
		if !w.removes() {
			continue
		}
		protectOne(in, w, unresolved || incomplete)
	}
}

// protectOne applies the first matching protection, in order of precedence.
func protectOne(in Input, w *work, usageUnknown bool) {
	s := in.Settings
	switch {
	case s.ProtectInUse && usageUnknown:
		w.set(core.DecisionUnknownUsage, core.Reason{
			Kind: "usage", Ref: "unknown",
			Message: "usage of this repository could not be fully determined (fail-closed)",
		})
	case s.ProtectInUse && len(w.item.Usage) > 0:
		w.set(core.DecisionBlockedInUse, core.Reason{Kind: "usage", Ref: "in-use"})
	case s.ProtectRepository:
		w.set(core.DecisionProtected, core.Reason{Kind: "protection", Ref: "protectedReferences", Message: "whole repository protected"})
	case slices.Contains(s.SelfDigests, w.m.Digest):
		w.set(core.DecisionProtected, core.Reason{Kind: "protection", Ref: "self", Message: "tidekeeper's own image"})
	case w.m.Immutable:
		w.set(core.DecisionProtected, core.Reason{Kind: "protection", Ref: "immutable", Message: "locked or immutable in the provider"})
	case referenced(s.ProtectedReferences, w.m):
		w.set(core.DecisionProtected, core.Reason{Kind: "protection", Ref: "protectedReferences"})
	default:
		protectTags(s.ProtectedTags, w)
	}
}

// referenced reports whether a protected reference names the manifest by
// digest or by one of its tags.
func referenced(refs []string, m core.Manifest) bool {
	for _, r := range refs {
		if r == string(m.Digest) || slices.Contains(m.TagNames(), r) {
			return true
		}
	}
	return false
}

// protectTags blocks deletion of a manifest carrying a protected tag and drops
// protected tags from an untag list.
func protectTags(patterns []string, w *work) {
	if len(patterns) == 0 {
		return
	}
	reason := core.Reason{Kind: "protection", Ref: "protectedTags"}
	if w.item.Decision == core.DecisionDelete {
		if slices.ContainsFunc(w.m.TagNames(), func(t string) bool { return matchAny(patterns, t) }) {
			w.set(core.DecisionProtected, reason)
		}
		return
	}
	kept := slices.DeleteFunc(slices.Clone(w.item.UntagTags), func(t string) bool { return matchAny(patterns, t) })
	if len(kept) == 0 {
		w.set(core.DecisionProtected, reason)
		return
	}
	w.item.UntagTags = kept
}

// matchAny reports whether name matches one of the glob patterns. Invalid
// patterns are rejected at validation time; here they simply never match.
func matchAny(patterns []string, name string) bool {
	for _, p := range patterns {
		if ok, err := path.Match(p, name); err == nil && ok {
			return true
		}
	}
	return false
}

// protectChildren keeps every child of an index, and every referrer of a
// manifest, that is not being deleted,
// repeating until no change because a protected child may itself be an index.
func protectChildren(ws []*work) {
	byDigest := map[core.Digest]*work{}
	referrers := map[core.Digest][]*work{}
	for _, w := range ws {
		byDigest[w.m.Digest] = w
		if w.item.Subject != "" {
			referrers[w.item.Subject] = append(referrers[w.item.Subject], w)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, w := range ws {
			if w.item.Decision == core.DecisionDelete {
				continue
			}
			changed = protectIndexChildren(w, byDigest) || changed
			changed = protectReferrers(w, referrers[w.m.Digest]) || changed
		}
	}
}

// protectReferrers keeps the signatures, SBOMs and attestations of a
// manifest that stays: deleting them could break admission policies that
// require a signature (ADR 0048).
func protectReferrers(subject *work, refs []*work) bool {
	changed := false
	for _, r := range refs {
		if r.item.Decision != core.DecisionDelete {
			continue
		}
		r.set(core.DecisionProtected, core.Reason{Kind: "protection", Ref: "subject", Message: "referrer of kept " + string(subject.m.Digest)})
		changed = true
	}
	return changed
}

func protectIndexChildren(parent *work, byDigest map[core.Digest]*work) bool {
	changed := false
	for _, c := range parent.m.Children {
		child, ok := byDigest[c]
		if !ok || child.item.Decision != core.DecisionDelete {
			continue
		}
		child.set(core.DecisionProtected, core.Reason{Kind: "protection", Ref: "index", Message: "child of kept index " + string(parent.m.Digest)})
		changed = true
	}
	return changed
}
