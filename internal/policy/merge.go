package policy

import (
	"slices"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// Outcome is the result of merging a manifest's votes, before hard
// protections and safeguards are applied.
type Outcome struct {
	Decision  core.Decision
	Winner    string // winning rule ID, or "default"
	UntagTags []string
	Votes     []core.Vote
}

// Merge applies the conservative merge of ADR 0008: any keep wins; otherwise
// any full delete; otherwise surplus tags are removed (duplicates always,
// partial tag matches only with untagSurplusTags); otherwise keep.
func Merge(v *Votes, untagSurplus bool) Outcome {
	out := Outcome{Votes: v.All}
	untag := untagCandidates(v, untagSurplus)
	switch {
	case len(v.Keep) > 0:
		out.Decision, out.Winner = core.DecisionKeep, v.Keep[0]
		if len(untag) > 0 {
			out.Decision, out.UntagTags = core.DecisionUntag, untag
		}
	case len(v.Delete) > 0:
		out.Decision, out.Winner = core.DecisionDelete, v.Delete[0]
	case len(untag) > 0:
		out.Decision, out.UntagTags = core.DecisionUntag, untag
		out.Winner = v.Untag[untag[0]][0]
	default:
		out.Decision, out.Winner = core.DecisionKeep, "default"
	}
	return out
}

// untagCandidates lists tags that may be removed: never a tag a keep rule
// matched explicitly.
func untagCandidates(v *Votes, untagSurplus bool) []string {
	var tags []string
	for t := range v.Untag {
		if v.KeepTags[t] || (!v.dupUntag[t] && !untagSurplus) {
			continue
		}
		tags = append(tags, t)
	}
	slices.Sort(tags)
	return tags
}
