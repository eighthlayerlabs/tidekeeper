package cli

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/collector"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// usageCollector collects each allowlisted cluster at most once per run
// (spec 5.1: usage is computed once and shared by every registry).
type usageCollector struct {
	ctx      context.Context
	clusters map[string]config.Cluster
	kubeEnv  kube.Env
	resolver *registryResolver
	now      time.Time
	log      *slog.Logger

	mu   sync.Mutex
	done map[string]*collected
}

type collected struct {
	once sync.Once
	snap usage.Snapshot
	err  error
}

func newUsageCollector(ctx context.Context, b Binary, c common, rt Runtime, f *config.File, now time.Time, log *slog.Logger) *usageCollector {
	baseDir := filepath.Dir(c.config)
	secrets := auth.NewResolver(rt.LookupEnv, baseDir)
	clusters := map[string]config.Cluster{}
	for _, cl := range clustersOf(f, baseDir) {
		clusters[cl.Name] = cl
	}
	env := providers.Env{Secrets: secrets, Logger: log, UserAgent: "tidekeeper/" + buildinfo.Get().Version}
	return &usageCollector{
		ctx: ctx, clusters: clusters, now: now, log: log, done: map[string]*collected{},
		kubeEnv:  kube.Env{Secrets: secrets, LookupEnv: rt.LookupEnv},
		resolver: newRegistryResolver(b, f, env),
	}
}

// Collect implements sources.Loader.Collect.
func (u *usageCollector) Collect(cluster string) (usage.Snapshot, error) {
	u.mu.Lock()
	c, ok := u.done[cluster]
	if !ok {
		c = &collected{}
		u.done[cluster] = c
	}
	u.mu.Unlock()
	c.once.Do(func() { c.snap, c.err = u.collect(cluster) })
	return c.snap, c.err
}

func (u *usageCollector) collect(name string) (usage.Snapshot, error) {
	cl, ok := u.clusters[name]
	if !ok {
		return usage.Snapshot{}, fmt.Errorf("cluster %s is not in the allowlist", name)
	}
	cfg, err := kube.ConfigFor(cl, u.kubeEnv)
	if err != nil {
		return usage.Snapshot{}, err
	}
	snap, err := collector.Collect(u.ctx, collector.Options{
		Cluster: name, Client: kube.NewClient(cfg, nil), Resolver: u.resolver, Now: u.now, Relevant: u.resolver.relevant,
	})
	u.log.Info("cluster usage collected", "cluster", name, "complete", snap.Complete,
		"references", len(snap.References), "unresolved", len(snap.Unresolved))
	return snap, err
}

// registryResolver resolves tags through the adapters of the registries in
// the configuration; other registries are not relevant to this run.
type registryResolver struct {
	byHost map[string]*config.Registry
	open   func(*config.Registry) (providers.Provider, error)

	mu       sync.Mutex
	adapters map[string]providers.TagResolver
}

func newRegistryResolver(b Binary, f *config.File, env providers.Env) *registryResolver {
	factory, ferr := adapterFor(b, f.Provider)
	r := &registryResolver{byHost: map[string]*config.Registry{}, adapters: map[string]providers.TagResolver{}}
	for i := range f.Registries {
		r.byHost[usage.NormalizeRegistry(f.Registries[i].Endpoint)] = &f.Registries[i]
	}
	r.open = func(reg *config.Registry) (providers.Provider, error) {
		if ferr != nil {
			return nil, ferr
		}
		return factory(reg, env)
	}
	return r
}

func (r *registryResolver) relevant(registry string) bool {
	_, ok := r.byHost[usage.NormalizeRegistry(registry)]
	return ok
}

// ResolveTag implements collector.TagResolver.
func (r *registryResolver) ResolveTag(ctx context.Context, registry, repo, tag string) (core.Digest, error) {
	a, err := r.adapter(usage.NormalizeRegistry(registry))
	if err != nil {
		return "", err
	}
	return a.ResolveTag(ctx, repo, tag)
}

func (r *registryResolver) adapter(host string) (providers.TagResolver, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a, ok := r.adapters[host]; ok {
		return a, nil
	}
	reg, ok := r.byHost[host]
	if !ok {
		return nil, fmt.Errorf("registry %s is not configured", host)
	}
	p, err := r.open(reg)
	if err != nil {
		return nil, err
	}
	a, ok := p.(providers.TagResolver)
	if !ok {
		return nil, fmt.Errorf("the %s adapter cannot resolve tags", reg.Name)
	}
	r.adapters[host] = a
	return a, nil
}
