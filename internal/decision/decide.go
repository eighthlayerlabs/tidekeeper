package decision

import (
	"slices"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
)

// DecideRepository computes the plan of one repository. It is pure: same
// input, same output, in a stable order (newest first, digest as tie-break).
func DecideRepository(in Input) RepoPlan {
	ms := slices.Clone(in.Manifests)
	core.SortNewestFirst(ms)
	ws := initialItems(in, ms)
	plan := RepoPlan{Name: in.Repository}
	applyProtections(in, ws)
	protectChildren(ws) // a hard protection: before safeguards count deletions
	plan.Blocked = applySafeguards(in, ws)
	protectChildren(ws) // again: a safeguard may have kept an index
	plan.Items = make([]Item, len(ws))
	for i, w := range ws {
		plan.Items[i] = w.item
	}
	plan.Summary = Summarize(plan.Items)
	return plan
}

// initialItems scopes manifests, runs the rules on images and merges votes.
// Referrers out of scope are evaluated by orphanReferrers rules only (ADR
// 0047): a referrer those rules do not select stays protected, so other
// rules (an age rule, say) never reach signatures and SBOMs.
func initialItems(in Input, ms []core.Manifest) []*work {
	var evaluated, referrers []core.Manifest
	orphanRules := policy.OrphanRules(in.Settings.Rules)
	ws := make([]*work, 0, len(ms))
	for _, m := range ms {
		w := &work{m: m, item: baseItem(in, m)}
		switch _, isReferrer := m.Referent(); {
		case inScope(m, in.Settings.ArtifactTypes):
			evaluated = append(evaluated, m)
		case isReferrer && len(orphanRules) > 0:
			referrers = append(referrers, m)
			protectArtifact(w)
		default:
			protectArtifact(w)
		}
		ws = append(ws, w)
	}
	ballot := policy.EvaluateIn(in.Settings.Rules, evaluated, ms, in.Now)
	orphans := policy.EvaluateIn(orphanRules, referrers, ms, in.Now)
	for _, w := range ws {
		if v, ok := ballot[w.m.Digest]; ok {
			applyOutcome(w, policy.Merge(v, in.Settings.UntagSurplusTags))
		} else if v, ok := orphans[w.m.Digest]; ok && len(v.All) > 0 {
			applyOutcome(w, policy.Merge(v, in.Settings.UntagSurplusTags))
		}
	}
	return ws
}

func protectArtifact(w *work) {
	w.set(core.DecisionProtected, core.Reason{
		Kind: "protection", Ref: "artifactType",
		Message: "non-image artifact; evaluated only when its type is listed in artifactTypes",
	})
}

func baseItem(in Input, m core.Manifest) Item {
	return Item{
		Digest: m.Digest, Tags: m.TagNames(), MediaType: m.MediaType, Created: m.Created, Updated: m.Updated,
		SizeBytes: m.SizeBytes, Usage: usageOf(in, m.Digest),
	}
}

func usageOf(in Input, d core.Digest) []core.UsageRef {
	if in.Usage == nil {
		return nil
	}
	return in.Usage.Uses(in.Registry, in.Repository, d)
}

// inScope reports whether a manifest is evaluated by rules (ADR 0003).
func inScope(m core.Manifest, allowed []string) bool {
	if m.ArtifactType == core.UsageSnapshotArtifactType {
		return false
	}
	if m.IsImage() {
		return true
	}
	return slices.Contains(allowed, m.ArtifactType) || (m.ArtifactType == "" && slices.Contains(allowed, m.MediaType))
}

func applyOutcome(w *work, o policy.Outcome) {
	kind := "rule"
	if o.Winner == "default" {
		kind = "default"
	}
	w.item.Votes = o.Votes
	w.set(o.Decision, core.Reason{Kind: kind, Ref: o.Winner})
	w.item.UntagTags = o.UntagTags
}

// Summarize counts decisions and the bytes deletions would reclaim. Layers can
// be shared between manifests, so the figure is an upper bound (ADR 0018).
func Summarize(items []Item) Summary {
	s := Summary{Total: len(items), ByDecision: map[core.Decision]int{}, ReclaimIsBound: true}
	for _, it := range items {
		s.ByDecision[it.Decision]++
		if it.Decision == core.DecisionDelete {
			s.ReclaimBytes += it.SizeBytes
		}
	}
	return s
}
