package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/logging"
	"github.com/eighthlayerlabs/tidekeeper/internal/output"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/file"
	"github.com/eighthlayerlabs/tidekeeper/internal/sources"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

type validateResult = validate.Result

// planInputs are the flags that feed a plan.
type planInputs struct {
	inventory, referenceTime string
	usageFiles               stringList
}

func (p *planInputs) register(fs *flag.FlagSet) {
	fs.StringVar(&p.inventory, "inventory-file", "", "offline inventory file (JSON) instead of listing the registry")
	fs.Var(&p.usageFiles, "usage-file", "extra usage snapshot applied to every registry (repeatable)")
	fs.StringVar(&p.referenceTime, "reference-time", "", "RFC 3339 reference time to reproduce a plan (default: now)")
}

// load reads (or lists) the inventories, extra usage snapshots and reference time.
func (p planInputs) load(ctx context.Context, b Binary, c common, rt Runtime, f *config.File, baseDir, registry string, log *slog.Logger) (plan.Options, int) {
	extra, err := loadSnapshots(p.usageFiles)
	if err != nil {
		writeLine(rt.Stderr, "invalid usage snapshot: "+err.Error())
		return plan.Options{}, ExitInput
	}
	now, err := referenceTime(p.referenceTime, rt.Clock)
	if err != nil {
		writeLine(rt.Stderr, "invalid --reference-time: "+err.Error())
		return plan.Options{}, ExitUsage
	}
	env, err := config.EnvOverrides(rt.LookupEnv)
	if err != nil {
		writeLine(rt.Stderr, "invalid environment override: "+err.Error())
		return plan.Options{}, ExitInput
	}
	listing, code := p.inventories(ctx, b, rt, f, baseDir, registry, log)
	if code != ExitOK {
		return plan.Options{}, code
	}
	loader := sources.Loader{File: f, BaseDir: baseDir, Now: now, Extra: extra}
	return plan.Options{
		Binary: b.Name, Version: buildinfo.Get().Version, File: f, Inventories: listing.inventories,
		InventoryErrors: listing.errors, Now: now, ApplyFlag: c.apply, Env: env, Registry: registry,
		UsageFor: func(r *config.Registry) (*usage.Index, []string) {
			res := loader.ForRegistry(r)
			return res.Index, res.Notes
		},
	}, ExitOK
}

// inventories reads --inventory-file, or lists the registries live.
func (p planInputs) inventories(ctx context.Context, b Binary, rt Runtime, f *config.File, baseDir, registry string, log *slog.Logger) (liveListing, int) {
	if p.inventory == "" {
		return listRegistries(ctx, b, rt, f, baseDir, registry, log), ExitOK
	}
	inv, err := file.Load(p.inventory)
	if err != nil {
		writeLine(rt.Stderr, "invalid inventory: "+err.Error())
		return liveListing{}, ExitInput
	}
	return liveListing{inventories: inv}, ExitOK
}

// runPlan: validation phases 1-5, registry listing (or --inventory-file), then
// the plan. Phase 6 (preflight) arrives in F6.
func runPlan(b Binary, args []string, rt Runtime) int {
	var c common
	var in planInputs
	var registry string
	fs := newFlagSet("plan", rt)
	c.register(fs, rt)
	in.register(fs)
	fs.StringVar(&registry, "registry", "", "plan only this registry")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if c.config == "" {
		writeLine(rt.Stderr, "plan: --config is required")
		return ExitUsage
	}
	log, err := newLogger(c, rt)
	if err != nil {
		writeLine(rt.Stderr, "plan: "+err.Error())
		return ExitUsage
	}
	return planAfterValidation(b, c, in, registry, rt, log)
}

func planAfterValidation(b Binary, c common, in planInputs, registry string, rt Runtime, log *slog.Logger) int {
	res := validateConfig(b, c, rt, registry)
	if res.Report.Failed() {
		log.Error("configuration is invalid; nothing planned", "exitCode", res.Report.ExitCode)
		_ = writeReport(c, rt, res.Report)
		return res.Report.ExitCode
	}
	opts, code := in.load(rt.context(), b, c, rt, res.File, filepath.Dir(c.config), registry, log)
	if code != ExitOK {
		return code
	}
	p, err := plan.Build(opts)
	if err != nil {
		log.Error("cannot build plan", logging.Err(err))
		return ExitInternal
	}
	render := func(w io.Writer) error { return output.Render(w, p, c.renderOptions()) }
	if err := withOutput(c, func(f *os.File) error { return render(f) }, func() error { return render(rt.Stdout) }); err != nil {
		log.Error("cannot write plan", logging.Err(err))
		return ExitInternal
	}
	logPlan(log, p)
	return planExitCode(p)
}

func loadSnapshots(paths []string) ([]usage.Snapshot, error) {
	var snaps []usage.Snapshot
	for _, p := range paths {
		fh, err := os.Open(p) // #nosec G304 -- operator-provided input file
		if err != nil {
			return nil, err
		}
		s, err := usage.Decode(fh)
		_ = fh.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		snaps = append(snaps, s)
	}
	return snaps, nil
}

func referenceTime(s string, c clock.Clock) (time.Time, error) {
	if s == "" {
		return clock.ReferenceTime(c), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	return t.UTC().Truncate(time.Second), err
}

func logPlan(log *slog.Logger, p plan.Plan) {
	for _, r := range p.Registries {
		log.Info("registry planned", "registry", r.Name, "status", r.Status, "authorized", r.Apply.Authorized,
			"delete", r.Summary.ByDecision["delete"], "untag", r.Summary.ByDecision["untag"], "planHash", p.PlanHash)
	}
}

// planExitCode: 0 if every registry planned, 80 if some failed, 60 if all failed.
func planExitCode(p plan.Plan) int {
	switch {
	case p.Summary.Failed == 0:
		return ExitOK
	case p.Summary.Failed < p.Summary.Registries:
		return ExitPartial
	default:
		return ExitRegistry
	}
}
