// Package explain shows the effective configuration of every scope, where each
// value comes from, the compiled rules and, given an inventory, why a manifest
// got its decision (spec 4.1 `explain`, 5.6).
package explain

import (
	"fmt"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
)

// Explanation is the output of `explain`.
type Explanation struct {
	Config     string     `json:"config"`
	Provider   string     `json:"provider"`
	Registries []Registry `json:"registries"`
}

// Registry explains one registry.
type Registry struct {
	Name     string    `json:"name"`
	Endpoint string    `json:"endpoint"`
	Scopes   []Scope   `json:"scopes"`
	Decision *Decision `json:"decision,omitempty"`
}

// Scope is the registry itself, one override pattern or one named repository.
type Scope struct {
	Scope     string                  `json:"scope"`
	Effective map[string]config.Value `json:"effective,omitempty"`
	Rules     []RuleView              `json:"rules,omitempty"`
	Error     string                  `json:"error,omitempty"`
}

// RuleView is a compiled rule in readable form.
type RuleView struct {
	ID   string `json:"id"`
	Rule string `json:"rule"`
}

// Decision explains the outcome for one manifest.
type Decision struct {
	Repository string        `json:"repository"`
	Item       decision.Item `json:"item"`
	Steps      []string      `json:"steps"`
}

// Options select what to explain.
type Options struct {
	Registry   string // only this registry
	Repository string // resolve this repository instead of every override pattern
	// Env holds the TIDEKEEPER_* overrides, the last layer of the hierarchy,
	// so the explanation matches what plan and apply use.
	Env config.Settings
}

// Build explains the configuration of every selected registry.
func Build(path string, f *config.File, o Options) Explanation {
	ex := Explanation{Config: path, Provider: f.Provider}
	for i := range f.Registries {
		r := &f.Registries[i]
		if o.Registry != "" && r.Name != o.Registry {
			continue
		}
		ex.Registries = append(ex.Registries, Registry{Name: r.Name, Endpoint: r.Endpoint, Scopes: scopes(f, r, i, o)})
	}
	return ex
}

// scopes resolves the registry scope plus each override, or one repository.
func scopes(f *config.File, r *config.Registry, idx int, o Options) []Scope {
	if o.Repository != "" {
		return []Scope{scope(f, r, idx, o.Env, "repository "+o.Repository, o.Repository)}
	}
	out := []Scope{scope(f, r, idx, o.Env, "registry", "")}
	for _, ov := range r.Repositories {
		out = append(out, scope(f, r, idx, o.Env, "repository:"+ov.Match, ov.Match))
	}
	return out
}

func scope(f *config.File, r *config.Registry, idx int, env config.Settings, label, repo string) Scope {
	eff, err := config.Resolve(f, r, repo, env)
	if err != nil {
		return Scope{Scope: label, Error: err.Error()}
	}
	sc := Scope{Scope: label, Effective: config.View(eff)}
	ds, err := config.ToDecision(eff, r.ProtectedReferences, repo, fmt.Sprintf("registries[%d].rules", idx))
	if err != nil {
		sc.Error = err.Error()
		return sc
	}
	for _, rule := range ds.Rules {
		sc.Rules = append(sc.Rules, RuleView{ID: rule.ID, Rule: policy.Describe(rule)})
	}
	return sc
}

// Narrate turns a decided item into the steps that produced it.
func Narrate(it decision.Item) []string {
	steps := []string{votesStep(it.Votes)}
	switch it.Reason.Kind {
	case "rule":
		steps = append(steps, mergeStep(it))
	case "default":
		steps = append(steps, "no rule selected it: kept by default")
	default:
		steps = append(steps, fmt.Sprintf("%s %q decided: %s", it.Reason.Kind, it.Reason.Ref, orDash(it.Reason.Message)))
	}
	if len(it.Usage) > 0 {
		u := it.Usage[0]
		steps = append(steps, fmt.Sprintf("in use by %s/%s/%s %s (%d workload(s))", u.Cluster, u.Namespace, strings.ToLower(u.Kind), u.Name, len(it.Usage)))
	}
	return append(steps, "final decision: "+string(it.Decision))
}

func votesStep(votes []core.Vote) string {
	if len(votes) == 0 {
		return "no rule voted"
	}
	parts := make([]string, len(votes))
	for i, v := range votes {
		parts[i] = v.Rule + "=" + v.Action
	}
	return "rule votes: " + strings.Join(parts, ", ")
}

func mergeStep(it decision.Item) string {
	switch it.Decision {
	case core.DecisionKeep:
		return "merge: a keep vote wins (rule " + it.Reason.Ref + ")"
	case core.DecisionUntag:
		return "merge: remove surplus tags " + strings.Join(it.UntagTags, ",") + " (rule " + it.Reason.Ref + ")"
	default:
		return "merge: no keep vote, so the delete vote of rule " + it.Reason.Ref + " wins"
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
