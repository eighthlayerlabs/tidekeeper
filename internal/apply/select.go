// Package apply turns a plan into registry deletions (phase 7, ADR 0010,
// 0040): it selects the actions a fresh plan and, when given, the reviewed
// plan agree on, then executes them one by one, revalidating each digest
// right before touching it.
package apply

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
)

// Kinds of action.
const (
	KindDelete = "delete"
	KindUntag  = "untag"
)

// Action is one planned registry mutation.
type Action struct {
	Repository string      `json:"repository"`
	Digest     core.Digest `json:"digest"`
	Kind       string      `json:"kind"`
	// Tags: for a delete, the tags the digest had when planned (revalidated);
	// for an untag, the tags to remove.
	Tags []string `json:"tags,omitempty"`
	// Subject, for a referrer, is the manifest it points to: the delete
	// runs only once that manifest is gone (ADR 0048).
	Subject core.Digest `json:"subject,omitempty"`
	Index   bool        `json:"-"`
}

// Outcome of an action in the report.
type Outcome string

// Outcomes.
const (
	OutcomeDeleted Outcome = "deleted"
	OutcomeUntag   Outcome = "untagged"
	OutcomeNoOp    Outcome = "noop"
	// OutcomeChanged: the registry or usage changed since a plan; not touched.
	OutcomeChanged Outcome = "skipped-changed"
	// OutcomeNotReviewed: the fresh plan deletes it, the reviewed plan did not.
	OutcomeNotReviewed Outcome = "skipped-not-reviewed"
	OutcomeFailed      Outcome = "failed"
	// OutcomeNotRun: not attempted (interrupted, or the registry stopped).
	OutcomeNotRun Outcome = "not-run"
)

// Result is the outcome of one action.
type Result struct {
	Action
	Outcome Outcome `json:"outcome"`
	Message string  `json:"message,omitempty"`
}

type key struct {
	repo   string
	digest core.Digest
}

// Select returns the actions to execute for one registry, in a safe order
// (untags, then indexes, then manifests), plus the results of what is
// skipped because the reviewed plan disagrees. reviewed is nil when apply
// runs on its own fresh plan.
func Select(fresh plan.Registry, reviewed *plan.Registry) ([]Action, []Result) {
	freshItems := items(fresh)
	var actions []Action
	var skipped []Result
	var reviewedItems map[key]decision.Item
	if reviewed != nil {
		reviewedItems = items(*reviewed)
	}
	for k, it := range freshItems {
		a, ok := actionOf(k, it)
		if !ok {
			continue
		}
		if reviewed != nil {
			if outcome, msg := agrees(it, reviewedItems[k]); outcome != "" {
				skipped = append(skipped, Result{Action: a, Outcome: outcome, Message: msg})
				continue
			}
		}
		actions = append(actions, a)
	}
	if reviewed != nil {
		skipped = append(skipped, withdrawn(freshItems, reviewedItems)...)
	}
	sortActions(actions)
	slices.SortFunc(skipped, func(a, b Result) int { return compareAction(a.Action, b.Action) })
	return actions, skipped
}

// withdrawn reports the reviewed plan's actions the fresh plan no longer
// takes (for example, the image is in use now).
func withdrawn(fresh, reviewed map[key]decision.Item) []Result {
	var out []Result
	for k, it := range reviewed {
		a, ok := actionOf(k, it)
		if !ok {
			continue
		}
		now, exists := fresh[k]
		_, freshAction := actionOf(k, now)
		switch {
		case !exists:
			out = append(out, Result{Action: a, Outcome: OutcomeNoOp, Message: "no longer in the registry"})
		case !freshAction: // when both act, Select already reported the disagreement
			out = append(out, Result{Action: a, Outcome: OutcomeChanged, Message: fmt.Sprintf("the fresh plan decides %s (%s)", now.Decision, now.Reason.Ref)})
		}
	}
	return out
}

// agrees returns "" when the reviewed plan took the same action on the
// same state, otherwise the outcome and why.
func agrees(fresh, reviewed decision.Item) (Outcome, string) {
	switch {
	case reviewed.Digest == "":
		return OutcomeNotReviewed, "not in the reviewed plan"
	case reviewed.Decision != fresh.Decision:
		return OutcomeNotReviewed, fmt.Sprintf("the reviewed plan decided %s", reviewed.Decision)
	case !slices.Equal(sorted(fresh.Tags), sorted(reviewed.Tags)):
		return OutcomeChanged, fmt.Sprintf("tags changed since the reviewed plan: %v, now %v", reviewed.Tags, fresh.Tags)
	case !slices.Equal(sorted(fresh.UntagTags), sorted(reviewed.UntagTags)):
		return OutcomeChanged, "the tags to remove changed since the reviewed plan"
	}
	return "", ""
}

func items(r plan.Registry) map[key]decision.Item {
	out := map[key]decision.Item{}
	for _, repo := range r.Repositories {
		for _, it := range repo.Items {
			out[key{repo.Name, it.Digest}] = it
		}
	}
	return out
}

func actionOf(k key, it decision.Item) (Action, bool) {
	switch it.Decision {
	case core.DecisionDelete:
		return Action{Repository: k.repo, Digest: k.digest, Kind: KindDelete, Tags: sorted(it.Tags), Subject: it.Subject, Index: isIndex(it.MediaType)}, true
	case core.DecisionUntag:
		return Action{Repository: k.repo, Digest: k.digest, Kind: KindUntag, Tags: sorted(it.UntagTags)}, true
	}
	return Action{}, false
}

func isIndex(mediaType string) bool {
	return strings.HasSuffix(mediaType, "image.index.v1+json") || strings.HasSuffix(mediaType, "manifest.list.v2+json")
}

// sortActions: untags first (they never remove a manifest), then indexes
// before manifests (a deleted child must not leave a dangling index that is
// still pullable), then referrers, after their subjects (ADR 0048), then by
// repository and digest.
func sortActions(as []Action) {
	slices.SortStableFunc(as, compareAction)
}

func compareAction(a, b Action) int {
	return cmp.Or(
		cmp.Compare(rank(a), rank(b)),
		strings.Compare(a.Repository, b.Repository),
		strings.Compare(string(a.Digest), string(b.Digest)),
	)
}

func rank(a Action) int {
	switch {
	case a.Kind == KindUntag:
		return 0
	case a.Subject != "":
		return 3
	case a.Index:
		return 1
	}
	return 2
}

func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}
