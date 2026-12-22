package cli

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/lock"
	"github.com/eighthlayerlabs/tidekeeper/internal/logging"
	"github.com/eighthlayerlabs/tidekeeper/internal/output"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// Exit codes of apply (ADR 0016).
const (
	ExitApply       = 70
	ExitLocked      = 90
	ExitInterrupted = 91
)

// maxPlanFile bounds a reviewed plan file.
const maxPlanFile = 256 << 20

// runApply: phases 1-6 and a fresh plan, phase 7 (reviewed plan, lock),
// then the deletions (ADR 0010, 0040). Without both keys nothing is
// deleted and the report says which key is missing.
func runApply(b Binary, args []string, rt Runtime) int {
	var c common
	var in planInputs
	var registry, planFile string
	fs := newFlagSet("apply", rt)
	c.register(fs, rt)
	in.register(fs)
	fs.StringVar(&registry, "registry", "", "apply only this registry")
	fs.StringVar(&planFile, "plan-file", "", "reviewed plan (from plan --output-file): only what it deletes is deleted")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if c.config == "" || in.inventory != "" || in.referenceTime != "" {
		writeLine(rt.Stderr, "apply: --config is required; --inventory-file and --reference-time are plan-only")
		return ExitUsage
	}
	log, err := newLogger(c, rt)
	if err != nil {
		writeLine(rt.Stderr, "apply: "+err.Error())
		return ExitUsage
	}
	res := validateConfig(b, c, rt, registry)
	if res.Report.Failed() {
		log.Error("configuration is invalid; nothing applied", "exitCode", res.Report.ExitCode)
		_ = writeReport(c, rt, res.Report)
		return res.Report.ExitCode
	}
	return applyValidated(b, c, in, rt, res.File, registry, planFile, log)
}

func applyValidated(b Binary, c common, in planInputs, rt Runtime, f *config.File, registry, planFile string, log *slog.Logger) int {
	ctx := rt.context()
	baseDir := filepath.Dir(c.config)
	opts, code := in.load(ctx, b, c, rt, f, baseDir, registry, log)
	if code != ExitOK {
		return code
	}
	fresh, err := plan.Build(opts)
	if err != nil {
		log.Error("cannot build plan", logging.Err(err))
		return ExitInternal
	}
	ro := apply.RunOptions{Fresh: fresh, Concurrency: maxConcurrentRegistries(f), Logger: log}
	if planFile != "" {
		reviewed, err := reviewedPlan(planFile, fresh, f)
		if err != nil {
			log.Error("phase 7: reviewed plan rejected; nothing applied", "planFile", planFile, logging.Err(err))
			return ExitApply
		}
		ro.Reviewed = &reviewed
	}
	if ro.Open, err = registryOpener(b, rt, f, baseDir, log); err != nil {
		log.Error("cannot open registries", logging.Err(err))
		return ExitInternal
	}
	if ro.Lock, err = registryLocker(rt, fresh.ConfigHash, log); err != nil {
		log.Error("phase 7: no registry lock available; nothing applied", logging.Err(err))
		return ExitApply
	}
	report := apply.Run(ctx, ro)
	render := func(w io.Writer) error { return output.RenderApply(w, report, c.renderOptions()) }
	if err := withOutput(c, func(fh *os.File) error { return render(fh) }, func() error { return render(rt.Stdout) }); err != nil {
		log.Error("cannot write apply report", logging.Err(err))
		return ExitInternal
	}
	logApply(log, report)
	return applyExitCode(report)
}

// reviewedPlan reads and checks a reviewed plan file (phase 7).
func reviewedPlan(path string, fresh plan.Plan, f *config.File) (plan.Plan, error) {
	maxAge := apply.DefaultPlanMaxAge
	if f.PlanMaxAge != "" {
		d, err := units.ParseDuration(f.PlanMaxAge)
		if err != nil {
			return plan.Plan{}, err
		}
		maxAge = d
	}
	fh, err := os.Open(path) // #nosec G304 -- operator-provided plan file
	if err != nil {
		return plan.Plan{}, err
	}
	defer func() { _ = fh.Close() }()
	var p plan.Plan
	dec := json.NewDecoder(io.LimitReader(fh, maxPlanFile))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return plan.Plan{}, fmt.Errorf("%s: not a tidekeeper plan: %w", path, err)
	}
	return p, apply.CheckReviewed(p, fresh, maxAge)
}

// registryOpener returns the adapters by registry name; each must resolve
// tags (revalidation).
func registryOpener(b Binary, rt Runtime, f *config.File, baseDir string, log *slog.Logger) (func(string) (apply.Target, error), error) {
	factory, err := adapterFor(b, f.Provider)
	if err != nil {
		return nil, err
	}
	env := providers.Env{Secrets: auth.NewResolver(rt.LookupEnv, baseDir), Logger: log, UserAgent: "tidekeeper/" + buildinfo.Get().Version}
	return func(name string) (apply.Target, error) {
		for i := range f.Registries {
			if f.Registries[i].Name != name {
				continue
			}
			p, err := factory(&f.Registries[i], env)
			if err != nil {
				return nil, err
			}
			t, ok := p.(apply.Target)
			if !ok {
				return nil, fmt.Errorf("the %s adapter cannot revalidate tags; apply is not supported", f.Provider)
			}
			return t, nil
		}
		return nil, fmt.Errorf("registry %s is not configured", name)
	}, nil
}

// registryLocker: a Lease when running in a pod (POD_NAMESPACE set by the
// chart), otherwise a local flock (ADR 0015).
func registryLocker(rt Runtime, configHash string, log *slog.Logger) (apply.Locker, error) {
	ns, inPod := rt.LookupEnv("POD_NAMESPACE")
	if _, k8s := rt.LookupEnv("KUBERNETES_SERVICE_HOST"); inPod && ns != "" && k8s {
		cfg, err := kube.ConfigFor(config.Cluster{Name: "self", InCluster: true}, kube.Env{LookupEnv: rt.LookupEnv})
		if err != nil {
			return nil, err
		}
		return lock.Lease{
			API: kube.NewClient(cfg, nil), Namespace: ns, Holder: envOr(rt, "POD_NAME", "tidekeeper") + "/" + runID(),
			ConfigHash: configHash, Version: buildinfo.Get().Version, Logger: log,
		}, nil
	}
	dir, err := lock.StateDir(rt.LookupEnv)
	if err != nil {
		return nil, err
	}
	return lock.File{Dir: dir}, nil
}

func runID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func logApply(log *slog.Logger, r apply.Report) {
	for _, reg := range r.Registries {
		log.Info("registry applied", "registry", reg.Name, "status", reg.Status, "deleted", reg.Counts[apply.OutcomeDeleted],
			"untagged", reg.Counts[apply.OutcomeUntag], "skipped", reg.Counts[apply.OutcomeChanged]+reg.Counts[apply.OutcomeNotReviewed],
			"failed", reg.Counts[apply.OutcomeFailed], "planHash", r.PlanHash, "reviewedPlanHash", r.ReviewedPlanHash)
	}
}

// applyExitCode (ADR 0016): 91 interrupted; 90 every registry locked; 0 when
// nothing failed; 80 when some registries failed and others succeeded; 70
// when every registry that was not skipped failed.
func applyExitCode(r apply.Report) int {
	if r.Interrupted {
		return ExitInterrupted
	}
	var ok, failed, locked int
	for _, reg := range r.Registries {
		switch reg.Status {
		case apply.StatusFailed:
			failed++
		case apply.StatusLocked:
			locked++
		default:
			ok++
		}
	}
	switch {
	case locked > 0 && locked == len(r.Registries):
		return ExitLocked
	case failed == 0:
		return ExitOK
	case ok > 0:
		return ExitPartial
	}
	return ExitApply
}
