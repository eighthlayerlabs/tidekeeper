package validate

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/internal/schedule"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// phaseSemantics runs the offline semantic checks (spec 5.9 phase 3).
func phaseSemantics(st *state, c *collector) {
	p, ok := checkProvider(st, c)
	if !ok {
		return
	}
	checkRegistryIdentity(st.file, p, c)
	checkSelectedRegistry(st, c)
	checkPlanMaxAge(st.file, c)
	checkSchedule(st.file, c)
	clusters := checkClusters(st, c)
	externals := checkExternalSources(st.file, c)
	for i := range st.file.Registries {
		r := &st.file.Registries[i]
		base := fmt.Sprintf("registries[%d]", i)
		checkReferences(r, p, base, c)
		checkDiscovery(r, p, base, c)
		checkTransport(r, p, base, c)
		checkOverrides(r, p, base, c)
		checkScopes(st.file, r, i, p, c)
		checkUsageSources(st.file, r, base, clusters, externals, c)
	}
	c.checks = dedupeChecks(c.checks)
}

// checkPlanMaxAge: a valid, positive duration of at most 7 days (a week-old
// reviewed plan is already a different registry).
func checkPlanMaxAge(f *config.File, c *collector) {
	if f.PlanMaxAge == "" {
		return
	}
	d, err := units.ParseDuration(f.PlanMaxAge)
	switch {
	case err != nil:
		c.fail("plan-max-age", "planMaxAge", err.Error())
	case d <= 0 || d > 7*24*time.Hour:
		c.fail("plan-max-age", "planMaxAge", "planMaxAge must be greater than 0 and at most 7d")
	}
}

// checkSchedule: the cron expression of run parses and fires.
func checkSchedule(f *config.File, c *collector) {
	if f.Schedule == "" {
		return
	}
	if _, err := schedule.Parse(f.Schedule); err != nil {
		c.fail("schedule", "schedule", err.Error())
	}
}

// checkProvider: the file's provider must be handled by this binary.
func checkProvider(st *state, c *collector) (*spec.Provider, bool) {
	p, ok := spec.Lookup(st.file.Provider)
	if !ok {
		c.fail("provider", "provider", fmt.Sprintf("unknown provider %q", st.file.Provider))
		return nil, false
	}
	if !slices.Contains(st.opts.Providers, p.Name) {
		c.fail("provider", "provider", fmt.Sprintf("provider %q is not handled by this binary (handles: %s)", st.file.Provider, strings.Join(st.opts.Providers, ", ")))
		return nil, false
	}
	c.ok("provider", "provider", "provider "+p.Name+" matches the binary")
	return p, true
}

// checkRegistryIdentity: unique names, unique endpoints, provider endpoint format.
func checkRegistryIdentity(f *config.File, p *spec.Provider, c *collector) {
	names, endpoints := map[string]int{}, map[string]int{}
	for i, r := range f.Registries {
		base := fmt.Sprintf("registries[%d]", i)
		if j, dup := names[r.Name]; dup {
			c.fail("registry-name", base+".name", fmt.Sprintf("duplicate registry name %q (also registries[%d])", r.Name, j))
		}
		names[r.Name] = i
		ep := strings.ToLower(r.Endpoint)
		if j, dup := endpoints[ep]; dup {
			c.fail("registry-endpoint", base+".endpoint", fmt.Sprintf("endpoint %q is managed twice (also registries[%d]); one registry, one manager", r.Endpoint, j))
		}
		endpoints[ep] = i
		if err := p.ValidateEndpoint(r.Endpoint); err != nil {
			c.fail("registry-endpoint", base+".endpoint", err.Error())
			continue
		}
		c.ok("registry-endpoint", base+".endpoint", "endpoint format valid")
	}
}

var (
	tagRe    = regexp.MustCompile(`^[\w][\w.-]{0,127}$`)
	digestRe = regexp.MustCompile(`^[a-z0-9]+(?:[.+_-][a-z0-9]+)*:[a-zA-Z0-9=_-]{32,}$`)
)

// checkReferences validates protectedReferences entries.
func checkReferences(r *config.Registry, p *spec.Provider, base string, c *collector) {
	for j, e := range r.ProtectedReferences {
		at := fmt.Sprintf("%s.protectedReferences[%d]", base, j)
		name, ref, isRef := config.SplitProtectedRef(e)
		if err := validateRepoOrPattern(p, name); err != nil {
			c.fail("protected-reference", at, err.Error())
			continue
		}
		switch {
		case !isRef:
		case strings.Contains(e, "@") && !digestRe.MatchString(ref):
			c.fail("protected-reference", at, fmt.Sprintf("invalid digest %q", ref))
		case !strings.Contains(e, "@") && !tagRe.MatchString(ref):
			c.fail("protected-reference", at, fmt.Sprintf("invalid tag %q", ref))
		}
	}
}

// validateRepoOrPattern accepts a valid repository name or a valid glob.
func validateRepoOrPattern(p *spec.Provider, name string) error {
	if strings.ContainsAny(name, "*?[\\") {
		if _, err := path.Match(name, ""); err != nil {
			return fmt.Errorf("invalid repository pattern %q: %w", name, err)
		}
		return nil
	}
	return p.ValidateRepository(name)
}

// checkOverrides validates repository override patterns and warns about
// patterns that may match the same repository with equal specificity.
func checkOverrides(r *config.Registry, p *spec.Provider, base string, c *collector) {
	seen := map[string]int{}
	for j, o := range r.Repositories {
		at := fmt.Sprintf("%s.repositories[%d].match", base, j)
		if k, dup := seen[o.Match]; dup {
			c.fail("repository-override", at, fmt.Sprintf("duplicate override %q (also repositories[%d])", o.Match, k))
		}
		seen[o.Match] = j
		if err := validateRepoOrPattern(p, o.Match); err != nil {
			c.fail("repository-override", at, err.Error())
		}
	}
	warnAmbiguousPatterns(r, base, c)
}

// warnAmbiguousPatterns flags pairs with the same specificity whose literal
// prefixes are compatible: both could match one repository, and the run would
// then fail for it.
func warnAmbiguousPatterns(r *config.Registry, base string, c *collector) {
	for a := 0; a < len(r.Repositories); a++ {
		for b := a + 1; b < len(r.Repositories); b++ {
			pa, pb := r.Repositories[a].Match, r.Repositories[b].Match
			if pa == pb || !config.SameSpecificity(pa, pb) {
				continue
			}
			la, lb := literalPrefix(pa), literalPrefix(pb)
			if strings.HasPrefix(la, lb) || strings.HasPrefix(lb, la) {
				c.warn("repository-override", fmt.Sprintf("%s.repositories[%d].match", base, b),
					fmt.Sprintf("%q and %q have the same specificity and may both match a repository; that repository would fail to plan", pa, pb))
			}
		}
	}
}

func literalPrefix(p string) string {
	if i := strings.IndexAny(p, "*?[\\"); i >= 0 {
		return p[:i]
	}
	return p
}

// dedupeChecks removes identical checks produced by inherited scopes.
func dedupeChecks(in []Check) []Check {
	seen := map[Check]bool{}
	var out []Check
	for _, ch := range in {
		if !seen[ch] {
			seen[ch] = true
			out = append(out, ch)
		}
	}
	return out
}

// checkSelectedRegistry: --registry must name a registry of the file.
func checkSelectedRegistry(st *state, c *collector) {
	if st.opts.Registry == "" {
		return
	}
	for _, r := range st.file.Registries {
		if r.Name == st.opts.Registry {
			return
		}
	}
	c.fail("registry", "", fmt.Sprintf("--registry %q is not defined in the configuration", st.opts.Registry))
}
