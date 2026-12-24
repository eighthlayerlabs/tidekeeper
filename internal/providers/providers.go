// Package providers defines the interface every registry adapter implements
// and the provider-independent listing that builds an inventory from it.
// Adapters live in sub-packages; this package imports no SDK.
package providers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/par"
)

// Outcome is the result of a delete or untag call.
type Outcome string

// Outcomes. NoOp means the object was already gone: retries are idempotent.
const (
	Deleted  Outcome = "deleted"
	Untagged Outcome = "untagged"
	NoOp     Outcome = "noop"
)

// Errors adapters wrap so callers can react without knowing the provider.
var (
	// ErrUnsupported: the registry does not allow the operation (e.g. deletes disabled).
	ErrUnsupported = errors.New("operation not supported by the registry")
	// ErrDenied: the credentials lack permission (401/403).
	ErrDenied = errors.New("permission denied by the registry")
	// ErrRepositoryNotFound: the repository does not exist.
	ErrRepositoryNotFound = errors.New("repository not found")
	// ErrNotFound: the tag or manifest does not exist (the repository may
	// not either, when the registry cannot tell: a HEAD 404 has no body).
	ErrNotFound = errors.New("manifest or tag not found")
	// ErrNoCatalog: the registry cannot list its repositories.
	ErrNoCatalog = errors.New("registry does not expose a repository catalog; set discovery.repositories")
)

// Provider is a live registry adapter. Implementations must be safe for
// concurrent use.
type Provider interface {
	// ListRepositories returns every repository name the credentials can see.
	ListRepositories(ctx context.Context) ([]string, error)
	// ListManifests returns the manifests of one repository with their tags.
	ListManifests(ctx context.Context, repo string) ([]core.Manifest, error)
	// Delete removes a manifest by digest (and with it every tag pointing to it).
	Delete(ctx context.Context, repo string, digest core.Digest) (Outcome, error)
	// Untag removes one tag without deleting the manifest.
	Untag(ctx context.Context, repo, tag string) (Outcome, error)
}

// Env carries what adapters need from the process.
type Env struct {
	Secrets   auth.Resolver
	Logger    *slog.Logger
	UserAgent string
}

// Factory builds the adapter for one configured registry.
type Factory func(r *config.Registry, env Env) (Provider, error)

// ListOptions tune Inventory.
type ListOptions struct {
	// Concurrency bounds parallel repository listings (default 4).
	Concurrency int
	Logger      *slog.Logger
}

// Inventory lists a registry: the repositories of discovery.repositories, or
// the catalog otherwise. Any failure fails the whole inventory, so a registry
// is never planned from a partial view (fail-closed).
func Inventory(ctx context.Context, r *config.Registry, p Provider, o ListOptions) (core.Inventory, error) {
	repos, err := repositories(ctx, r, p)
	if err != nil {
		return core.Inventory{}, err
	}
	out := make([]core.Repository, len(repos))
	err = par.Each(ctx, len(repos), concurrency(o.Concurrency), func(ctx context.Context, i int) error {
		ms, err := p.ListManifests(ctx, repos[i])
		if err != nil {
			return fmt.Errorf("repository %s: %w", repos[i], err)
		}
		out[i] = core.Repository{Name: repos[i], Manifests: ms}
		return nil
	})
	if err != nil {
		return core.Inventory{}, err
	}
	if o.Logger != nil {
		o.Logger.Info("registry listed", "registry", r.Name, "repositories", len(out), "manifests", countManifests(out))
	}
	return core.Inventory{Registry: r.Name, Repositories: out}, nil
}

// repositories returns the sorted, de-duplicated repository names to list.
func repositories(ctx context.Context, r *config.Registry, p Provider) ([]string, error) {
	var names []string
	if r.Discovery != nil && len(r.Discovery.Repositories) > 0 {
		names = slices.Clone(r.Discovery.Repositories)
	} else {
		var err error
		if names, err = p.ListRepositories(ctx); err != nil {
			return nil, fmt.Errorf("list repositories: %w", err)
		}
	}
	slices.SortFunc(names, strings.Compare)
	return slices.Compact(names), nil
}

func concurrency(n int) int {
	if n <= 0 {
		return 4
	}
	return n
}

func countManifests(rs []core.Repository) int {
	n := 0
	for _, r := range rs {
		n += len(r.Manifests)
	}
	return n
}
