package validate

import (
	"errors"
	"fmt"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// scope is one place where settings resolve: the registry itself or one of
// its repository overrides (resolved as if a repository were named like the pattern).
type scope struct {
	name string // "" for the registry scope
	path string
}

func scopesOf(r *config.Registry, base string) []scope {
	out := []scope{{name: "", path: base}}
	for j, o := range r.Repositories {
		out = append(out, scope{name: o.Match, path: fmt.Sprintf("%s.repositories[%d]", base, j)})
	}
	return out
}

// checkScopes compiles the effective rules of every scope and checks opt-ins,
// acknowledgements, provider capabilities and static rule conflicts.
func checkScopes(f *config.File, r *config.Registry, idx int, p *spec.Provider, c *collector) {
	base := fmt.Sprintf("registries[%d]", idx)
	compileFailed := false
	for _, sc := range scopesOf(r, base) {
		eff, err := config.Resolve(f, r, sc.name, config.Settings{})
		if err != nil {
			c.fail("repository-override", sc.path, err.Error())
			compileFailed = true
			continue
		}
		rulesPath := originPath(eff.Origins["rules"], base, r) + ".rules"
		ds, err := config.ToDecision(eff, r.ProtectedReferences, sc.name, rulesPath)
		if err != nil {
			reportCompileError(err, rulesPath, c)
			compileFailed = true
			continue
		}
		checkAcknowledgements(eff, base, r, c)
		checkCapabilities(ds, eff, p, rulesPath, c)
		staticRuleChecks(ds, rulesPath, c)
	}
	if !compileFailed {
		c.ok("rules", base+".rules", "rules compile in every scope")
	}
}

// originPath maps an origin level to the configuration path that set it.
func originPath(origin, base string, r *config.Registry) string {
	switch {
	case origin == config.OriginDefaults:
		return "defaults"
	case strings.HasPrefix(origin, "repository:"):
		pattern := strings.TrimPrefix(origin, "repository:")
		for j, o := range r.Repositories {
			if o.Match == pattern {
				return fmt.Sprintf("%s.repositories[%d]", base, j)
			}
		}
	}
	return base
}

// reportCompileError reports every located rule error.
func reportCompileError(err error, rulesPath string, c *collector) {
	for _, e := range flatten(err) {
		var fe *policy.FieldError
		if errors.As(e, &fe) {
			c.fail("rules", fe.Path, fe.Err.Error())
			continue
		}
		c.fail("rules", rulesPath, e.Error())
	}
}

// flatten unwraps errors.Join trees.
func flatten(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []error
		for _, e := range j.Unwrap() {
			out = append(out, flatten(e)...)
		}
		return out
	}
	return []error{err}
}

// checkAcknowledgements enforces the reasoned opt-ins of spec 5.1 and P14.
func checkAcknowledgements(eff config.Effective, base string, r *config.Registry, c *collector) {
	s := eff.Settings
	at := originPath(eff.Origins["protectInUse"], base, r) + ".protectInUse"
	if !*s.ProtectInUse && s.AllowDeletingInUse == nil {
		c.fail("protect-in-use", at, "protectInUse: false requires allowDeletingInUse with a reason")
	}
	if noBarrier(s) && s.AcknowledgeNoSafeguards == nil {
		c.fail("no-safeguards", at, "protectInUse is false and every safeguard is disabled; set acknowledgeNoSafeguards with a reason (ADR 0023)")
	}
}

// noBarrier: nothing would stop a bad rule from removing everything.
func noBarrier(s config.Settings) bool {
	g := s.Safeguards
	return !*s.ProtectInUse && *g.MinKeep == 0 && zeroDuration(*g.MinAge) &&
		*g.MaxDeletePercent >= 100 && *g.ProtectLastN == 0
}

// zeroDuration: any spelling of zero ("0d", "0m", "0d0h"…) disables minAge;
// an unparsable value is reported elsewhere and counts as a barrier here.
func zeroDuration(s string) bool {
	d, err := units.ParseDuration(s)
	return err == nil && d == 0
}

// checkCapabilities rejects rules needing data the provider lacks and warns
// about untag operations it cannot perform.
func checkCapabilities(ds decision.Settings, eff config.Effective, p *spec.Provider, rulesPath string, c *collector) {
	for _, r := range ds.Rules {
		if r.Sel.NotPulledFor != nil && !p.Capabilities.LastPulled {
			c.fail("capability", rulesPath, fmt.Sprintf("rule %s uses notPulledSinceDays but provider %s does not expose the last pull time", r.ID, p.Name))
		}
		if r.Sel.Duplicates != nil && !p.Capabilities.Untag {
			c.warn("capability", rulesPath, fmt.Sprintf("rule %s removes surplus tags but provider %s cannot untag; it will be skipped", r.ID, p.Name))
		}
	}
	if *eff.Settings.UntagSurplusTags && !p.Capabilities.Untag {
		c.warn("capability", rulesPath, fmt.Sprintf("untagSurplusTags has no effect: provider %s cannot untag", p.Name))
	}
}
