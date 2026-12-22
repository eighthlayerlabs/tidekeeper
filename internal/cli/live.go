package cli

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/logging"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/par"
)

// defaultMaxConcurrentRegistries applies when the file does not set it.
const defaultMaxConcurrentRegistries = 2

// liveListing is the result of listing the selected registries. A registry
// that cannot be listed has an error and no inventory; the others are not
// affected (spec 4.1: one registry's failure does not stop the rest).
type liveListing struct {
	inventories map[string]core.Inventory
	errors      map[string]error
	blockers    map[string][]string // apply blockers per registry (phase 6)
}

// listRegistries lists every registry of f (or only the selected one)
// through this binary's adapter for the file's provider. include, when not
// nil, skips registries for which it returns false (listed by the caller).
func listRegistries(ctx context.Context, b Binary, rt Runtime, f *config.File, baseDir, only string, log *slog.Logger, include func(*config.Registry) bool) liveListing {
	regs := selectedRegistries(f, only)
	if include != nil {
		regs = slices.DeleteFunc(regs, func(r *config.Registry) bool { return !include(r) })
	}
	out := liveListing{inventories: map[string]core.Inventory{}, errors: map[string]error{}}
	invs := make([]core.Inventory, len(regs))
	errs := make([]error, len(regs))
	factory, ferr := adapterFor(b, f.Provider)
	env := providers.Env{Secrets: auth.NewResolver(rt.LookupEnv, baseDir), Logger: log, UserAgent: "tidekeeper/" + buildinfo.Get().Version}
	_ = par.Each(ctx, len(regs), maxConcurrentRegistries(f), func(ctx context.Context, i int) error {
		if ferr != nil {
			errs[i] = ferr
			return nil
		}
		invs[i], errs[i] = listRegistry(ctx, factory, regs[i], env, log)
		return nil
	})
	for i, r := range regs {
		if errs[i] != nil {
			log.Error("registry listing failed; registry not planned", "registry", r.Name, logging.Err(errs[i]))
			out.errors[r.Name] = errs[i]
			continue
		}
		out.inventories[r.Name] = invs[i]
	}
	return out
}

func listRegistry(ctx context.Context, factory providers.Factory, r *config.Registry, env providers.Env, log *slog.Logger) (core.Inventory, error) {
	p, err := factory(r, env)
	if err != nil {
		return core.Inventory{}, err
	}
	return providers.Inventory(ctx, r, p, providers.ListOptions{Logger: log})
}

// adapterFor returns the binary's adapter for a provider name or alias.
func adapterFor(b Binary, provider string) (providers.Factory, error) {
	p, ok := spec.Lookup(provider)
	if !ok {
		return nil, fmt.Errorf("unknown provider %q", provider)
	}
	if f := b.Adapters[p.Name]; f != nil {
		return f, nil
	}
	return nil, fmt.Errorf("provider %s has no live adapter in %s yet; use --inventory-file", p.Name, b.Name)
}

func selectedRegistries(f *config.File, only string) []*config.Registry {
	var out []*config.Registry
	for i := range f.Registries {
		if only == "" || f.Registries[i].Name == only {
			out = append(out, &f.Registries[i])
		}
	}
	return out
}

func maxConcurrentRegistries(f *config.File) int {
	if f.MaxConcurrentRegistries != nil && *f.MaxConcurrentRegistries > 0 {
		return *f.MaxConcurrentRegistries
	}
	return defaultMaxConcurrentRegistries
}
