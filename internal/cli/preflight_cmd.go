package cli

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/preflight"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/sources"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// offlineBlocker explains why a plan built from --inventory-file can never be applied.
const offlineBlocker = "preflight not run: offline plan from --inventory-file"

// runPreflight: validation phases 1-5, then phase 6 against every selected
// registry. Nothing is listed or deleted. Exit 0 if no registry failed,
// 60 if all did, 80 otherwise (ADR 0016).
func runPreflight(b Binary, args []string, rt Runtime) int {
	var c common
	var registry string
	fs := newFlagSet("preflight", rt)
	c.register(fs, rt)
	fs.StringVar(&registry, "registry", "", "check only this registry")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if c.config == "" {
		writeLine(rt.Stderr, "preflight: --config is required")
		return ExitUsage
	}
	log, err := newLogger(c, rt)
	if err != nil {
		writeLine(rt.Stderr, "preflight: "+err.Error())
		return ExitUsage
	}
	res := validateConfig(b, c, rt, registry)
	if res.Report.Failed() {
		_ = writeReport(c, rt, res.Report)
		return res.Report.ExitCode
	}
	pf := runPhase6(rt.context(), b, c, rt, res.File, registry, log)
	rep := withPhase6(res.Report, pf)
	if err := writeReport(c, rt, rep); err != nil {
		writeLine(rt.Stderr, "preflight: "+err.Error())
		return ExitInternal
	}
	return rep.ExitCode
}

// runPhase6 runs preflight with this binary's adapters and logs every
// warning and failure.
func runPhase6(ctx context.Context, b Binary, c common, rt Runtime, f *config.File, registry string, log *slog.Logger) preflight.Result {
	factory, ferr := adapterFor(b, f.Provider)
	baseDir := filepath.Dir(c.config)
	secrets := auth.NewResolver(rt.LookupEnv, baseDir)
	env := providers.Env{Secrets: secrets, Logger: log, UserAgent: "tidekeeper/" + buildinfo.Get().Version}
	envSettings, _ := config.EnvOverrides(rt.LookupEnv)
	now := clock.ReferenceTime(rt.Clock)
	res := preflight.Run(ctx, preflight.Options{
		File: f, Registry: registry, Now: now, Concurrency: maxConcurrentRegistries(f),
		Clusters: clustersOf(f, baseDir),
		Kube: func(cl config.Cluster) (*kube.Client, error) {
			cfg, err := kube.ConfigFor(cl, kube.Env{Secrets: secrets, LookupEnv: rt.LookupEnv})
			if err != nil {
				return nil, err
			}
			return kube.NewClient(cfg, nil), nil
		},
		Sources: remoteSources(ctx, b, c, rt, f, now, log),
		ReuseLast: func(cl config.Cluster) error {
			_, _, err := newUsageCollector(ctx, b, c, rt, f, now, log).loadLast(cl)
			return err
		},
		Open: func(r *config.Registry) (providers.Provider, error) {
			if ferr != nil {
				return nil, ferr
			}
			return factory(r, env)
		},
		ApplyRequested: func(r *config.Registry) bool { return c.apply && !dryRun(f, r, envSettings) },
	})
	logPhase6(log, res)
	return res
}

// remoteSources is a loader able to read file, OCI and HTTPS snapshots.
func remoteSources(ctx context.Context, b Binary, c common, rt Runtime, f *config.File, now time.Time, log *slog.Logger) sources.Loader {
	uc := newUsageCollector(ctx, b, c, rt, f, now, log)
	return sources.Loader{File: f, BaseDir: filepath.Dir(c.config), Now: now, FetchOCI: uc.FetchOCI, FetchHTTPS: uc.FetchHTTPS}
}

// clustersOf returns the allowlist, inline or from clustersFrom (already
// validated in phase 3; a read error here leaves the list empty, so any
// cluster reference fails closed as "not found").
func clustersOf(f *config.File, baseDir string) []config.Cluster {
	if f.ClustersFrom == "" {
		return f.Clusters
	}
	path := f.ClustersFrom
	if !filepath.IsAbs(path) {
		path = filepath.Join(baseDir, path)
	}
	cls, _ := config.LoadClusters(path)
	return cls
}

// dryRun resolves the registry-level dryRun (the config apply key).
func dryRun(f *config.File, r *config.Registry, env config.Settings) bool {
	eff, err := config.Resolve(f, r, "", env)
	return err != nil || eff.Settings.DryRun == nil || *eff.Settings.DryRun
}

func logPhase6(log *slog.Logger, res preflight.Result) {
	for _, cl := range res.Clusters {
		logChecks(log, "cluster", cl.Name, cl.Checks)
	}
	for _, reg := range res.Registries {
		logChecks(log, "registry", reg.Name, reg.Checks)
	}
}

func logChecks(log *slog.Logger, kind, name string, checks []validate.Check) {
	for _, ch := range checks {
		switch ch.Status {
		case validate.StatusFail:
			log.Error("preflight check failed", kind, name, "check", ch.Code, "error.message", ch.Message)
		case validate.StatusWarn:
			log.Warn("preflight warning", kind, name, "check", ch.Code, "detail", ch.Message)
		}
	}
}

// withPhase6 appends phase 6 to a passed validation report.
func withPhase6(r validate.Report, pf preflight.Result) validate.Report {
	ph := pf.Phase()
	r.Phases = append(r.Phases, ph)
	switch ph.Status {
	case validate.StatusFail:
		r.Status = validate.StatusFail
	case validate.StatusWarn:
		if r.Status == validate.StatusOK {
			r.Status = validate.StatusWarn
		}
	}
	r.ExitCode = pf.ExitCode()
	return r
}

// blockersOf maps registry names to their phase 6 blockers.
func blockersOf(res preflight.Result) map[string][]string {
	out := map[string][]string{}
	for _, reg := range res.Registries {
		if b := reg.Blockers(); len(b) > 0 {
			out[reg.Name] = b
		}
	}
	return out
}
