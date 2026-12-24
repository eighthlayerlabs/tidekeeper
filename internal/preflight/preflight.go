// Package preflight runs validation phase 6 (spec 5.9): network, read-only
// checks against every selected registry before anything is listed or
// deleted. A failed check blocks apply for its registry (fail-closed); other
// registries are not affected. Nothing here modifies a registry.
package preflight

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/par"
)

// Phase number and name in reports (ADR 0016: exit code 60).
const (
	PhaseNumber = 6
	PhaseName   = "preflight"
)

// MaxClockSkew above which phase 6 fails (ADR 0017).
const MaxClockSkew = 5 * time.Minute

// maxPermissionChecks bounds delete permission probes per registry.
const maxPermissionChecks = 10

// Net resolves and dials; tests inject failures.
type Net interface {
	LookupHost(ctx context.Context, host string) ([]string, error)
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
}

// Options configure a preflight run.
type Options struct {
	File     *config.File
	Registry string // when set, only this registry
	// Open builds the adapter of a registry (the binary's providers.Factory).
	Open func(r *config.Registry) (providers.Provider, error)
	// ApplyRequested reports whether both apply keys are present for r: a
	// denied delete permission then fails instead of warning.
	ApplyRequested func(r *config.Registry) bool
	Now            time.Time
	Net            Net           // default: net.DefaultResolver and a 10 s dialer
	StepTimeout    time.Duration // the whole network check: DNS, TCP and TLS (default 10 s)
	Concurrency    int           // registries checked in parallel (default 2)
	// Clusters is the resolved allowlist (inline or clustersFrom); Kube
	// builds a client for one of them.
	Clusters []config.Cluster
	Kube     func(config.Cluster) (*kube.Client, error)
	// ReuseLast reports whether a cluster's lastSnapshot can be reused now
	// (nil error); used when the cluster itself fails.
	ReuseLast func(config.Cluster) error
	// Sources checks snapshot and external usage sources (nil: skipped).
	Sources interface {
		Check(config.UsageSourceRef) string
	}
}

// RegistryResult is the preflight of one registry.
type RegistryResult struct {
	Name   string
	Path   string // registries[i]
	Checks []validate.Check
	// Reachable is false when the registry could not be reached or
	// authenticated: listing it would only fail again.
	Reachable bool
}

// Failed reports whether any check failed (apply is blocked).
func (r RegistryResult) Failed() bool {
	for _, c := range r.Checks {
		if c.Status == validate.StatusFail {
			return true
		}
	}
	return false
}

// Blockers are the messages of the failed checks.
func (r RegistryResult) Blockers() []string {
	var out []string
	for _, c := range r.Checks {
		if c.Status == validate.StatusFail {
			out = append(out, "preflight "+c.Code+": "+c.Message)
		}
	}
	return out
}

// Result of a run, in configuration order.
type Result struct {
	Clusters   []ClusterResult
	Registries []RegistryResult
}

// Run checks the clusters the selected registries read usage from, then
// every selected registry; registries are independent of each other.
func Run(ctx context.Context, o Options) Result {
	o = withDefaults(o)
	cidx := usedClusters(o)
	clusters := make([]ClusterResult, len(cidx))
	_ = par.Each(ctx, len(cidx), o.Concurrency, func(ctx context.Context, k int) error {
		clusters[k] = checkCluster(ctx, o, cidx[k])
		return nil
	})
	failed := map[string]bool{}
	for _, cr := range clusters {
		failed[cr.Name] = cr.Failed()
	}
	var idx []int
	for i := range o.File.Registries {
		if o.Registry == "" || o.File.Registries[i].Name == o.Registry {
			idx = append(idx, i)
		}
	}
	out := make([]RegistryResult, len(idx))
	_ = par.Each(ctx, len(idx), o.Concurrency, func(ctx context.Context, k int) error {
		out[k] = checkRegistry(ctx, o, idx[k], failed)
		return nil
	})
	return Result{Clusters: clusters, Registries: out}
}

func withDefaults(o Options) Options {
	if o.Net == nil {
		o.Net = realNet{dialer: &net.Dialer{Timeout: 10 * time.Second}}
	}
	if o.StepTimeout <= 0 {
		o.StepTimeout = 10 * time.Second
	}
	if o.Concurrency <= 0 {
		o.Concurrency = 2
	}
	if o.ApplyRequested == nil {
		o.ApplyRequested = func(*config.Registry) bool { return false }
	}
	if o.Kube == nil {
		o.Kube = func(cl config.Cluster) (*kube.Client, error) {
			cfg, err := kube.ConfigFor(cl, kube.Env{})
			if err != nil {
				return nil, err
			}
			return kube.NewClient(cfg, nil), nil
		}
	}
	return o
}

// realNet is the process resolver and a dialer with a timeout.
type realNet struct{ dialer *net.Dialer }

func (n realNet) LookupHost(ctx context.Context, host string) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}

func (n realNet) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return n.dialer.DialContext(ctx, network, addr)
}

// Phase renders the result as validation phase 6: cluster checks first,
// then registry checks.
func (r Result) Phase() validate.Phase {
	ph := validate.Phase{Number: PhaseNumber, Name: PhaseName, Status: validate.StatusOK, Checks: []validate.Check{}}
	for _, cl := range r.Clusters {
		ph.Checks = append(ph.Checks, cl.Checks...)
	}
	for _, reg := range r.Registries {
		ph.Checks = append(ph.Checks, reg.Checks...)
	}
	for _, c := range ph.Checks {
		switch {
		case c.Status == validate.StatusFail:
			ph.Status = validate.StatusFail
		case c.Status == validate.StatusWarn && ph.Status == validate.StatusOK:
			ph.Status = validate.StatusWarn
		}
	}
	return ph
}

// ExitCode is 0 when no registry failed, 60 when all did, 80 otherwise (ADR 0016).
func (r Result) ExitCode() int {
	failed := 0
	for _, reg := range r.Registries {
		if reg.Failed() {
			failed++
		}
	}
	switch {
	case failed == 0:
		return 0
	case failed == len(r.Registries):
		return 60
	default:
		return 80
	}
}

// ByName indexes the results by registry name.
func (r Result) ByName() map[string]RegistryResult {
	out := make(map[string]RegistryResult, len(r.Registries))
	for _, reg := range r.Registries {
		out[reg.Name] = reg
	}
	return out
}

// checks accumulates one registry's or cluster's checks with its path prefix.
type checks struct {
	kind, name, path string // kind: "registry" (default) or "cluster"
	list             []validate.Check
}

// server names what is on the other side of the checks.
func (c *checks) server() string {
	if c.kind == "cluster" {
		return "API server"
	}
	return "registry"
}

func (c *checks) add(s validate.Status, code, format string, args ...any) {
	kind := c.kind
	if kind == "" {
		kind = "registry"
	}
	c.list = append(c.list, validate.Check{Status: s, Code: code, Path: c.path, Message: kind + " " + c.name + ": " + fmt.Sprintf(format, args...)})
}
