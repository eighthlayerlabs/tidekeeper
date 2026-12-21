package plan

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// Options are the inputs of a plan.
type Options struct {
	Binary, Version string
	File            *config.File
	Inventories     map[string]core.Inventory // by registry name
	InventoryErrors map[string]error          // registries whose listing failed
	Usage           *usage.Index
	Now             time.Time
	ApplyFlag       bool
	Env             config.Settings
	Registry        string // when set, only this registry is planned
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
	reg := Registry{Name: r.Name, Endpoint: r.Endpoint, Status: StatusOK}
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
	reg.Apply = authorize(*regEff.Settings.DryRun, o.ApplyFlag)
	reg.Warnings = registryWarnings(regEff, idx)
	if err := planRepositories(o, idx, r, inv, &reg); err != nil {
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
func planRepositories(o Options, idx int, r *config.Registry, inv core.Inventory, reg *Registry) error {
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
		rp := decision.DecideRepository(decision.Input{Registry: host, Repository: repo.Name, Manifests: repo.Manifests, Settings: ds, Usage: o.Usage, Now: o.Now})
		reg.Repositories = append(reg.Repositories, Repository{RepoPlan: rp, DryRun: *eff.Settings.DryRun, EffectiveConfig: view(eff)})
		reg.Warnings = append(reg.Warnings, ruleWarnings(ds, rp, idx)...)
	}
	return nil
}

// authorize evaluates the two independent apply keys (ADR 0010).
func authorize(dryRun, applyFlag bool) Authorization {
	var missing []string
	if dryRun {
		missing = append(missing, KeyConfig)
	}
	if !applyFlag {
		missing = append(missing, KeyDeployment)
	}
	return Authorization{Authorized: len(missing) == 0, MissingKeys: missing}
}

// view flattens the effective settings with their origins for the report.
func view(eff config.Effective) map[string]Effected {
	raw, err := json.Marshal(eff.Settings)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	out := map[string]Effected{}
	for k, v := range m {
		if nested, ok := v.(map[string]any); ok && k == "safeguards" {
			for nk, nv := range nested {
				out[k+"."+nk] = Effected{Value: nv, Origin: eff.Origins[k+"."+nk]}
			}
			continue
		}
		out[k] = Effected{Value: v, Origin: eff.Origins[k]}
	}
	return out
}
