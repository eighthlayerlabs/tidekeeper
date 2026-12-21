package cli

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/logging"
	"github.com/eighthlayerlabs/tidekeeper/internal/output"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/file"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// stringList is a repeatable string flag.
type stringList []string

func (s *stringList) String() string     { return fmt.Sprint(*s) }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

// planFlags are the flags of `plan`.
type planFlags struct {
	config, inventory, referenceTime, registry    string
	outputFormat, outputFile, logFormat, logLevel string
	usageFiles                                    stringList
	apply, pretty, verbose                        bool
}

func parsePlanFlags(args []string, rt Runtime) (planFlags, error) {
	var f planFlags
	fs := flag.NewFlagSet("plan", flag.ContinueOnError)
	fs.SetOutput(rt.Stderr)
	fs.StringVar(&f.config, "config", "", "configuration file (YAML or JSON)")
	fs.StringVar(&f.inventory, "inventory-file", "", "offline inventory file (JSON) instead of listing the registry")
	fs.Var(&f.usageFiles, "usage-file", "usage snapshot file (repeatable)")
	fs.StringVar(&f.referenceTime, "reference-time", "", "RFC 3339 reference time to reproduce a plan (default: now)")
	fs.StringVar(&f.registry, "registry", "", "plan only this registry")
	fs.BoolVar(&f.apply, "apply", envBool(rt, "TIDEKEEPER_APPLY"), "second apply key (reported only; plan never deletes)")
	fs.StringVar(&f.outputFormat, "output-format", "json", "json, table or markdown")
	fs.StringVar(&f.outputFile, "output-file", "", "write the plan to this file instead of stdout")
	fs.BoolVar(&f.pretty, "pretty", false, "indent JSON output")
	fs.BoolVar(&f.verbose, "verbose", false, "table/markdown: list every image, not only changes")
	fs.StringVar(&f.logFormat, "log-format", envOr(rt, "TIDEKEEPER_LOG_FORMAT", logging.FormatJSON), "json or text")
	fs.StringVar(&f.logLevel, "log-level", envOr(rt, "TIDEKEEPER_LOG_LEVEL", "info"), "debug, info, warn, error")
	if err := fs.Parse(args); err != nil {
		return f, err
	}
	if f.config == "" || f.inventory == "" {
		return f, errors.New("--config and --inventory-file are required (live registry listing arrives with the provider adapters)")
	}
	return f, nil
}

func envOr(rt Runtime, k, def string) string {
	if v, ok := rt.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

func envBool(rt Runtime, k string) bool {
	v, _ := strconv.ParseBool(envOr(rt, k, "false"))
	return v
}

// runPlan loads inputs, builds the plan and renders it.
func runPlan(binary string, args []string, rt Runtime) int {
	f, err := parsePlanFlags(args, rt)
	if err != nil {
		writeLine(rt.Stderr, "plan: "+err.Error())
		return ExitUsage
	}
	log, err := newLogger(f, rt)
	if err != nil {
		writeLine(rt.Stderr, "plan: "+err.Error())
		return ExitUsage
	}
	opts, code := planInputs(binary, f, rt, log)
	if code != ExitOK {
		return code
	}
	p, err := plan.Build(opts)
	if err != nil {
		log.Error("cannot build plan", logging.Err(err))
		return ExitInternal
	}
	if err := writePlan(f, rt, p); err != nil {
		log.Error("cannot write plan", logging.Err(err))
		return ExitInternal
	}
	logPlan(log, p)
	return planExitCode(p)
}

func newLogger(f planFlags, rt Runtime) (*slog.Logger, error) {
	return logging.New(rt.Stderr, logging.Options{
		Format: f.logFormat, Level: f.logLevel, Service: envOr(rt, "DD_SERVICE", ""),
		Version: envOr(rt, "DD_VERSION", buildinfo.Get().Version), Env: envOr(rt, "DD_ENV", ""),
	})
}

// planInputs loads configuration, inventory and usage; it maps failures to exit codes.
func planInputs(binary string, f planFlags, rt Runtime, log *slog.Logger) (plan.Options, int) {
	cfg, err := config.Load(f.config)
	if err != nil {
		log.Error("invalid configuration", logging.Err(err))
		return plan.Options{}, ExitInput
	}
	env, err := config.EnvOverrides(rt.LookupEnv)
	if err != nil {
		log.Error("invalid environment override", logging.Err(err))
		return plan.Options{}, ExitInput
	}
	inv, err := file.Load(f.inventory)
	if err != nil {
		log.Error("invalid inventory", logging.Err(err))
		return plan.Options{}, ExitInput
	}
	idx, err := loadUsage(f.usageFiles)
	if err != nil {
		log.Error("invalid usage snapshot", logging.Err(err))
		return plan.Options{}, ExitInput
	}
	now, err := referenceTime(f.referenceTime, rt.Clock)
	if err != nil {
		log.Error("invalid --reference-time", logging.Err(err))
		return plan.Options{}, ExitUsage
	}
	return plan.Options{
		Binary: binary, Version: buildinfo.Get().Version, File: cfg, Inventories: inv,
		Usage: idx, Now: now, ApplyFlag: f.apply, Env: env, Registry: f.registry,
	}, ExitOK
}

func loadUsage(paths []string) (*usage.Index, error) {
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
	return usage.NewIndex(snaps...), nil
}

func referenceTime(s string, c clock.Clock) (time.Time, error) {
	if s == "" {
		return clock.ReferenceTime(c), nil
	}
	t, err := time.Parse(time.RFC3339, s)
	return t.UTC().Truncate(time.Second), err
}

func writePlan(f planFlags, rt Runtime, p plan.Plan) error {
	w := rt.Stdout
	if f.outputFile != "" {
		fh, err := os.Create(f.outputFile) // #nosec G304 -- operator-chosen output path
		if err != nil {
			return err
		}
		defer func() { _ = fh.Close() }()
		w = fh
	}
	return output.Render(w, p, output.Options{Format: f.outputFormat, Pretty: f.pretty, Verbose: f.verbose})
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
