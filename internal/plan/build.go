package plan

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// Options are the inputs of a plan.
type Options struct {
	Binary, Version string
	File            *config.File
	Inventories     map[string]core.Inventory // by registry name
	InventoryErrors map[string]error          // registries whose listing failed
	Usage           *usage.Index              // used when UsageFor is nil
	// UsageFor resolves usage per registry (internal/sources); notes describe
	// sources that could not be used and become warnings.
	UsageFor  func(r *config.Registry) (*usage.Index, []string)
	Now       time.Time
	ApplyFlag bool
	Env       config.Settings
	Registry  string // when set, only this registry is planned
	// ApplyBlockers per registry name: reasons apply is not allowed even
	// with both keys (phase 6 failures, preflight not run).
	ApplyBlockers map[string][]string
}

// Build computes the plan. A registry that cannot be planned is reported as
// failed without affecting the others.
func Build(o Options) (Plan, error) {
	cfgHash, err := HashJSON(o.File)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{
		SchemaVersion: SchemaVersion, GeneratedBy: GeneratedBy{Binary: o.Binary, Version: o.Version},
		Provider: o.File.Provider, ReferenceTime: o.Now, ConfigHash: cfgHash, Mode: "plan", Disclaimer: Disclaimer,
		Warnings: fixedWarnings(),
	}
	for i := range o.File.Registries {
		r := &o.File.Registries[i]
		if o.Registry != "" && r.Name != o.Registry {
			continue
		}
		p.Registries = append(p.Registries, buildRegistry(o, i, r))
	}
	applyGlobalLimit(o.File, &p)
	p.Summary = totals(p.Registries)
	p.PlanHash, err = Hash(p)
	return p, err
}

// fixedWarnings are always present (grilling D6, D14).
func fixedWarnings() []Warning {
	return []Warning{
		{Code: "rollback-history-unprotected", Message: "deployment history outside the live cluster state (e.g. Helm revisions) is not a usage source unless helmReleases is enabled; rollbacks to older revisions may need deleted images"},
		{Code: "undeclared-usage-unprotected", Message: "images used outside the declared usage sources (VMs, serverless, CI, laptops) are not protected"},
	}
}

func buildRegistry(o Options, idx int, r *config.Registry) Registry {
	// Blockers are recorded even when the registry then fails, so the report
	// always says why apply is not allowed.
	reg := Registry{Name: r.Name, Endpoint: r.Endpoint, Status: StatusOK, Apply: Authorization{BlockedBy: o.ApplyBlockers[r.Name]}}
	inv, ok := o.Inventories[r.Name]
	if err := o.InventoryErrors[r.Name]; err != nil || !ok {
		reg.Status = StatusFailed
		reg.Reason = &core.Reason{Kind: "error", Ref: "inventory", Message: inventoryMessage(err)}
		return reg
	}
	regEff, err := config.Resolve(o.File, r, "", o.Env)
	if err != nil {
		return failed(reg, err)
	}
	reg.Apply = authorize(*regEff.Settings.DryRun, o.ApplyFlag, o.ApplyBlockers[r.Name])
	reg.Warnings = registryWarnings(regEff, idx)
	idxUsage, notes := usageFor(o, r)
	for _, n := range notes {
		reg.Warnings = append(reg.Warnings, Warning{Code: "usage-source-unavailable", Path: fmt.Sprintf("registries[%d]", idx), Message: n})
	}
	if err := planRepositories(o, idx, r, inv, idxUsage, &reg); err != nil {
		return failed(reg, err)
	}
	applyRegistryLimit(*regEff.Settings.Safeguards.MaxDeletePerRun, &reg)
	reg.Summary = registrySummary(reg.Repositories)
	return reg
}

func inventoryMessage(err error) string {
	if err == nil {
		return "no inventory available for this registry"
	}
	return err.Error()
}

func failed(reg Registry, err error) Registry {
	reg.Status, reg.Repositories = StatusFailed, nil
	reg.Reason = &core.Reason{Kind: "error", Ref: "config", Message: err.Error()}
	return reg
}

// planRepositories decides every repository of the inventory, sorted by name.
func planRepositories(o Options, idx int, r *config.Registry, inv core.Inventory, idxUsage *usage.Index, reg *Registry) error {
	repos := slices.Clone(inv.Repositories)
	slices.SortFunc(repos, func(a, b core.Repository) int { return strings.Compare(a.Name, b.Name) })
	host := usage.NormalizeRegistry(r.Endpoint)
	for _, repo := range repos {
		eff, err := config.Resolve(o.File, r, repo.Name, o.Env)
		if err != nil {
			return err
		}
		ds, err := config.ToDecision(eff, r.ProtectedReferences, repo.Name, fmt.Sprintf("registries[%d].rules", idx))
		if err != nil {
			return err
		}
		rp := decision.DecideRepository(decision.Input{Registry: host, Repository: repo.Name, Manifests: repo.Manifests, Settings: ds, Usage: idxUsage, Now: o.Now})
		if !canUntag(o.File.Provider) {
			skipUntags(&rp)
		}
		reg.Repositories = append(reg.Repositories, Repository{RepoPlan: rp, DryRun: *eff.Settings.DryRun, EffectiveConfig: config.View(eff)})
		reg.Warnings = append(reg.Warnings, ruleWarnings(ds, rp, idx)...)
	}
	return nil
}

// canUntag reports whether the provider can remove a single tag. An unknown
// provider never reaches planning (validation rejects it).
func canUntag(provider string) bool {
	p, ok := spec.Lookup(provider)
	return ok && p.Capabilities.Untag
}

// skipUntags turns untag decisions the provider cannot perform into
// skipped-unsupported: the plan shows them, apply never attempts them.
func skipUntags(rp *decision.RepoPlan) {
	changed := false
	for i := range rp.Items {
		it := &rp.Items[i]
		if it.Decision == core.DecisionUntag {
			it.Decision, it.UntagTags = core.DecisionSkippedUnsupport, nil
			it.Reason = core.Reason{Kind: "capability", Ref: "untag", Message: "the provider cannot remove a single tag"}
			changed = true
		}
	}
	if changed {
		rp.Summary = decision.Summarize(rp.Items)
	}
}

// usageFor returns the registry's usage index and notes.
func usageFor(o Options, r *config.Registry) (*usage.Index, []string) {
	if o.UsageFor != nil {
		return o.UsageFor(r)
	}
	return o.Usage, nil
}

// authorize evaluates the two independent apply keys (ADR 0010) and the
// blockers; any of them prevents apply.
func authorize(dryRun, applyFlag bool, blockers []string) Authorization {
	var missing []string
	if dryRun {
		missing = append(missing, KeyConfig)
	}
	if !applyFlag {
		missing = append(missing, KeyDeployment)
	}
	return Authorization{Authorized: len(missing) == 0 && len(blockers) == 0, MissingKeys: missing, BlockedBy: blockers}
}
