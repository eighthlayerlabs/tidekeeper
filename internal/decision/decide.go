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
	for _, w := range ws {
		if v, ok := ballot[w.m.Digest]; ok {
			applyOutcome(w, policy.Merge(v, in.Settings.UntagSurplusTags))
		}
	}
	if len(orphanRules) > 0 {
		cascade(in, ms, ws, evaluated, referrers, orphanRules)
	}
	return ws
}

// cascade (ADR 0048): a referrer whose subject this plan deletes is an
// orphan too, so orphanReferrers rules see the subjects that survive the
// plan, not the ones listed. It repeats until nothing changes (a signature
// of an SBOM whose image is deleted). If a protection or a safeguard keeps
// the subject later, protectChildren keeps its referrers again.
func cascade(in Input, ms []core.Manifest, ws []*work, evaluated, referrers []core.Manifest, orphanRules []policy.Rule) {
	byDigest := make(map[core.Digest]*work, len(ws))
	for _, w := range ws {
		byDigest[w.m.Digest] = w
	}
	inScope := inScopeReferrers(evaluated)
	for prev := -1; ; {
		alive := surviving(ms, ws)
		if len(alive) == prev {
			break
		}
		prev = len(alive)
		if len(inScope) > 0 {
			// Every rule again, over the same manifests (newest and
			// perStream count the same set), for in-scope referrers only.
			b := policy.EvaluateIn(in.Settings.Rules, evaluated, alive, in.Now)
			for _, d := range inScope {
				applyOutcome(byDigest[d], policy.Merge(b[d], in.Settings.UntagSurplusTags))
			}
		}
		for d, v := range policy.EvaluateIn(orphanRules, referrers, alive, in.Now) {
			if len(v.All) > 0 {
				applyOutcome(byDigest[d], policy.Merge(v, in.Settings.UntagSurplusTags))
			}
		}
	}
	noteCascaded(ws, byDigest)
}

func inScopeReferrers(evaluated []core.Manifest) []core.Digest {
	var out []core.Digest
	for _, m := range evaluated {
		if _, ok := m.Referent(); ok {
			out = append(out, m.Digest)
		}
	}
	return out
}

// noteCascaded explains deletions whose subject is listed, so this plan
// deletes it.
func noteCascaded(ws []*work, listed map[core.Digest]*work) {
	for _, w := range ws {
		if _, ok := listed[w.item.Subject]; ok && w.item.Decision == core.DecisionDelete {
			w.item.Reason.Message = "subject " + string(w.item.Subject) + " is deleted by this plan"
		}
	}
}

// surviving lists the manifests the plan does not delete so far: the
// subjects a referrer can still point to.
func surviving(ms []core.Manifest, ws []*work) []core.Manifest {
	out := make([]core.Manifest, 0, len(ms))
	for i, m := range ms {
		if ws[i].item.Decision != core.DecisionDelete {
			out = append(out, m)
		}
	}
	return out
}

func protectArtifact(w *work) {
	w.set(core.DecisionProtected, core.Reason{
		Kind: "protection", Ref: "artifactType",
		Message: "non-image artifact; evaluated only when its type is listed in artifactTypes",
	})
}

func baseItem(in Input, m core.Manifest) Item {
	return Item{
		Digest: m.Digest, Tags: m.TagNames(), MediaType: m.MediaType, Subject: subjectOf(m), Created: m.Created, Updated: m.Updated,
		SizeBytes: m.SizeBytes, Usage: usageOf(in, m.Digest),
	}
}

func usageOf(in Input, d core.Digest) []core.UsageRef {
	if in.Usage == nil {
		return nil
	}
	return in.Usage.Uses(in.Registry, in.Repository, d)
}

func subjectOf(m core.Manifest) core.Digest {
	if d, ok := m.Referent(); ok {
		return d
	}
	return ""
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
