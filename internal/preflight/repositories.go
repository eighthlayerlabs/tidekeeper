package preflight

import (
	"context"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// checkRepositories verifies every repository of discovery.repositories, or
// that the catalog can be listed. It returns existing repositories to probe
// for delete permission.
func checkRepositories(ctx context.Context, r *config.Registry, p providers.Provider, pr providers.Prober, c *checks) []string {
	if r.Discovery == nil || len(r.Discovery.Repositories) == 0 {
		return checkCatalog(ctx, p, c)
	}
	missing := validate.StatusFail
	if r.Preflight != nil && r.Preflight.MissingRepositories == "warn" {
		missing = validate.StatusWarn
	}
	var existing []string
	for _, repo := range r.Discovery.Repositories {
		ok, err := pr.RepositoryExists(ctx, repo)
		switch {
		case err != nil:
			c.add(validate.StatusFail, "repository", "%s cannot be read: %v", repo, err)
		case !ok:
			c.add(missing, "repository", "%s does not exist (preflight.missingRepositories: %s)", repo, missing)
		default:
			existing = append(existing, repo)
		}
	}
	if len(existing) > 0 {
		c.add(validate.StatusOK, "repository", "%d of %d declared repositories exist", len(existing), len(r.Discovery.Repositories))
	}
	return existing
}

func checkCatalog(ctx context.Context, p providers.Provider, c *checks) []string {
	repos, err := p.ListRepositories(ctx)
	if err != nil {
		c.add(validate.StatusFail, "repository", "cannot list repositories: %v", err)
		return nil
	}
	c.add(validate.StatusOK, "repository", "catalog lists %d repositories", len(repos))
	return repos
}

// checkDeletePermission probes up to maxPermissionChecks repositories
// (ADR 0013): granted is ok; denied fails when apply is requested and warns
// otherwise (plan-only identities are expected to lack delete); not
// verifiable warns unless requireVerifiedDeletePermission.
func checkDeletePermission(ctx context.Context, o Options, r *config.Registry, pr providers.Prober, repos []string, c *checks) {
	if len(repos) > maxPermissionChecks {
		repos = repos[:maxPermissionChecks]
	}
	strict := r.Preflight != nil && r.Preflight.RequireVerifiedDeletePermission
	applying := o.ApplyRequested(r)
	for _, repo := range repos {
		perm, detail, err := pr.DeletePermission(ctx, repo)
		switch {
		case err != nil:
			c.add(validate.StatusFail, "delete-permission", "%s: permission check failed: %v", repo, err)
		case perm == providers.PermissionGranted:
			c.add(validate.StatusOK, "delete-permission", "%s: %s", repo, detail)
		case perm == providers.PermissionDenied && applying:
			c.add(validate.StatusFail, "delete-permission", "%s: %s; apply blocked", repo, detail)
		case perm == providers.PermissionDenied:
			c.add(validate.StatusWarn, "delete-permission", "%s: %s; fine for plan, apply would be blocked", repo, detail)
		case strict:
			c.add(validate.StatusFail, "delete-permission", "%s: not verifiable (%s) and requireVerifiedDeletePermission is set", repo, detail)
		default:
			c.add(validate.StatusWarn, "delete-permission", "%s: not verifiable (%s)", repo, detail)
		}
	}
}
