package cli

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/collector"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	ociadapter "github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/snapshots"
	"github.com/eighthlayerlabs/tidekeeper/internal/sources"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// usageCollector collects each allowlisted cluster at most once per run
// (spec 5.1: usage is computed once and shared by every registry).
type usageCollector struct {
	ctx      context.Context
	baseDir  string
	clusters map[string]config.Cluster
	kubeEnv  kube.Env
	resolver *registryResolver
	now      time.Time
	log      *slog.Logger

	mu   sync.Mutex
	done map[string]*collected
	kube map[string]*kubeClient // one client per cluster: preflight and collection share it
}

type kubeClient struct {
	once   sync.Once
	client *kube.Client
	err    error
}

// kubeClient returns the cluster's client, built once per run (a
// workload-identity token is then fetched once, not per use).
func (u *usageCollector) kubeClient(cl config.Cluster) (*kube.Client, error) {
	u.mu.Lock()
	k, ok := u.kube[cl.Name]
	if !ok {
		k = &kubeClient{}
		u.kube[cl.Name] = k
	}
	u.mu.Unlock()
	k.once.Do(func() {
		cfg, err := kube.ConfigFor(cl, u.kubeEnv)
		if err != nil {
			k.err = err
			return
		}
		k.client = kube.NewClient(cfg, nil)
	})
	return k.client, k.err
}

// loader reads file, OCI and HTTPS snapshot sources through this
// collector's registry access; with collect, it also reads clusters.
func (u *usageCollector) loader(f *config.File, extra []usage.Snapshot, collect bool) sources.Loader {
	l := sources.Loader{File: f, BaseDir: u.baseDir, Now: u.now, Extra: extra, FetchOCI: u.FetchOCI, FetchHTTPS: u.FetchHTTPS}
	if collect {
		l.Collect = u.Collect
	}
	return l
}

type collected struct {
	once sync.Once
	snap usage.Snapshot
	err  error
}

func newUsageCollector(ctx context.Context, b Binary, c common, rt Runtime, f *config.File, now time.Time, log *slog.Logger) *usageCollector {
	baseDir := filepath.Dir(c.config)
	secrets := newResolver(rt, baseDir)
	clusters := map[string]config.Cluster{}
	for _, cl := range clustersOf(f, baseDir) {
		clusters[cl.Name] = cl
	}
	env := providerEnv(secrets, log)
	return &usageCollector{
		ctx: ctx, baseDir: baseDir, clusters: clusters, now: now, log: log, done: map[string]*collected{}, kube: map[string]*kubeClient{},
		kubeEnv:  kube.Env{Secrets: secrets, LookupEnv: rt.LookupEnv},
		resolver: newRegistryResolver(b, f, env),
	}
}

// FetchOCI implements sources.Loader.FetchOCI.
func (u *usageCollector) FetchOCI(ref string) (usage.Snapshot, error) {
	r, err := snapshots.ParseRef(ref)
	if err != nil {
		return usage.Snapshot{}, err
	}
	store, err := u.resolver.store(r.Host)
	if err != nil {
		return usage.Snapshot{}, err
	}
	return snapshots.FetchOCI(u.ctx, store, r)
}

// FetchHTTPS implements sources.Loader.FetchHTTPS.
func (u *usageCollector) FetchHTTPS(url string) (usage.Snapshot, error) {
	return snapshots.FetchHTTPS(u.ctx, snapshots.HTTPClient(), url)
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

// collect reads one cluster; with lastSnapshot it stores complete results
// and, when reading fails, reuses a fresh stored one (ReusedError).
func (u *usageCollector) collect(name string) (usage.Snapshot, error) {
	cl, ok := u.clusters[name]
	if !ok {
		return usage.Snapshot{}, fmt.Errorf("cluster %s is not in the allowlist", name)
	}
	snap, err := u.read(cl)
	u.log.Info("cluster usage collected", "cluster", name, "complete", snap.Complete,
		"references", len(snap.References), "unresolved", len(snap.Unresolved))
	if err == nil {
		u.saveLast(cl, snap)
		return snap, nil
	}
	if cl.LastSnapshot == nil {
		return snap, err
	}
	last, maxAge, lerr := u.loadLast(cl)
	if lerr != nil {
		return snap, fmt.Errorf("%w; %w", err, lerr)
	}
	u.log.Warn("cluster unreadable; reusing its last snapshot", "cluster", name, "collectedAt", last.CollectedAt, "error.message", err.Error())
	return last, &ReusedError{Cause: err, CollectedAt: last.CollectedAt, MaxAge: maxAge}
}

// readHelm reads the cluster's Helm release history (collect --source helm).
func (u *usageCollector) readHelm(cl config.Cluster) (usage.Snapshot, error) {
	failed := usage.Snapshot{Version: usage.SnapshotVersion, Source: cl.Name + "/helm", CollectedAt: u.now}
	h := cl.HelmReleases
	if h == nil {
		return failed, fmt.Errorf("cluster %s has no helmReleases", cl.Name)
	}
	client, err := u.kubeClient(cl)
	if err != nil {
		return failed, err
	}
	return collector.CollectHelm(u.ctx, collector.Options{
		Cluster: cl.Name, Client: client, Resolver: u.resolver, Now: u.now, Relevant: u.resolver.relevant,
	}, collector.HelmOptions{Namespaces: h.Namespaces, Revisions: h.Revisions, Driver: h.Driver})
}

func (u *usageCollector) read(cl config.Cluster) (usage.Snapshot, error) {
	failed := usage.Snapshot{Version: usage.SnapshotVersion, Source: cl.Name, CollectedAt: u.now}
	extra, err := extraKinds(cl)
	if err != nil {
		return failed, err
	}
	client, err := u.kubeClient(cl)
	if err != nil {
		return failed, err
	}
	return collector.Collect(u.ctx, collector.Options{
		Cluster: cl.Name, Client: client, Resolver: u.resolver, Now: u.now,
		Relevant: u.resolver.relevant, Extra: extra,
	})
}

// registryResolver resolves tags through the adapters of the registries in
// the configuration; other registries are not relevant to this run.
type registryResolver struct {
	byHost map[string]*config.Registry
	open   func(*config.Registry) (providers.Provider, error)

	userAgent string

	mu       sync.Mutex
	adapters map[string]providers.Provider
}

func newRegistryResolver(b Binary, f *config.File, env providers.Env) *registryResolver {
	factory, ferr := adapterFor(b, f.Provider)
	r := &registryResolver{byHost: map[string]*config.Registry{}, adapters: map[string]providers.Provider{}, userAgent: env.UserAgent}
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
	p, err := r.provider(host)
	if err != nil {
		return nil, err
	}
	a, ok := p.(providers.TagResolver)
	if !ok {
		return nil, fmt.Errorf("the adapter for %s cannot resolve tags", host)
	}
	return a, nil
}

// provider returns (and caches) the adapter of the configured registry host.
func (r *registryResolver) provider(host string) (providers.Provider, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.adapters[host]; ok {
		return p, nil
	}
	reg, ok := r.byHost[host]
	if !ok {
		return nil, fmt.Errorf("registry %s is not configured", host)
	}
	p, err := r.open(reg)
	if err != nil {
		return nil, err
	}
	r.adapters[host] = p
	return p, nil
}

// store returns the artifact store for host: the configured registry's
// adapter (its credentials), or anonymous TLS access for other hosts.
func (r *registryResolver) store(host string) (providers.ArtifactStore, error) {
	var p providers.Provider
	if _, ok := r.byHost[host]; ok {
		var err error
		if p, err = r.provider(host); err != nil {
			return nil, err
		}
	} else {
		a, err := ociadapter.New(ociadapter.Options{Endpoint: host, UserAgent: r.userAgent})
		if err != nil {
			return nil, err
		}
		p = a
	}
	s, ok := p.(providers.ArtifactStore)
	if !ok {
		return nil, fmt.Errorf("the adapter for %s cannot store artifacts", host)
	}
	return s, nil
}
