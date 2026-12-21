package plan

import (
	"fmt"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
)

// registryWarnings reports risky but acknowledged settings (spec 5.1, P14).
func registryWarnings(eff config.Effective, idx int) []Warning {
	var w []Warning
	path := fmt.Sprintf("registries[%d]", idx)
	if !*eff.Settings.ProtectInUse {
		reason := ""
		if a := eff.Settings.AllowDeletingInUse; a != nil {
			reason = a.Reason
		}
		w = append(w, Warning{Code: "protect-in-use-disabled", Path: path, Message: "images in use may be deleted in this registry; reason: " + reason})
	}
	if a := eff.Settings.AcknowledgeNoSafeguards; a != nil {
		w = append(w, Warning{Code: "no-safeguards", Path: path, Message: "every safeguard is disabled; reason: " + a.Reason})
	}
	return w
}

// ruleWarnings is the dynamic incompatibility analysis (ADR 0008): rules that
// matched nothing, and rules that matched but were always overruled.
func ruleWarnings(ds decision.Settings, rp decision.RepoPlan, idx int) []Warning {
	matched, won := map[string]bool{}, map[string]bool{}
	for _, it := range rp.Items {
		for _, v := range it.Votes {
			matched[v.Rule] = true
		}
		if it.Reason.Kind == "rule" {
			won[it.Reason.Ref] = true
		}
	}
	var w []Warning
	path := fmt.Sprintf("registries[%d].rules", idx)
	for _, r := range ds.Rules {
		switch {
		case !matched[r.ID]:
			w = append(w, Warning{Code: "rule-matched-nothing", Path: path, Message: fmt.Sprintf("rule %s matched no image in repository %s", r.ID, rp.Name)})
		case !won[r.ID]:
			w = append(w, Warning{Code: "rule-always-overruled", Path: path, Message: fmt.Sprintf("rule %s matched images in repository %s but another rule or protection always decided", r.ID, rp.Name)})
		}
	}
	return w
}
