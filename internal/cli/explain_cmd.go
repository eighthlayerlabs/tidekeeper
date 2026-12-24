package cli

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/explain"
	"github.com/eighthlayerlabs/tidekeeper/internal/output"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
)

// explainFlags extend the common flags.
type explainFlags struct {
	common
	registry, repository, digest string
	schedules                    string
	planInputs
}

// runExplain prints effective configuration per scope and, with an inventory
// and --digest, the steps behind one manifest's decision.
func runExplain(b Binary, args []string, rt Runtime) int {
	var f explainFlags
	fs := newFlagSet("explain", rt)
	f.common.register(fs, rt)
	f.planInputs.register(fs)
	fs.StringVar(&f.registry, "registry", "", "explain only this registry")
	fs.StringVar(&f.repository, "repository", "", "resolve this repository name")
	fs.StringVar(&f.digest, "digest", "", "with --inventory-file: explain this manifest's decision")
	fs.StringVar(&f.schedules, "schedules", "", "list the runs of rendered chart manifests (helm template output; - for stdin)")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if f.schedules != "" {
		return explainSchedules(f, rt)
	}
	if f.config == "" {
		writeLine(rt.Stderr, "explain: "+errNoConfig.Error())
		return ExitUsage
	}
	res := validateConfig(b, f.common, rt, f.registry)
	if res.Report.Failed() {
		_ = writeReport(f.common, rt, res.Report)
		return res.Report.ExitCode
	}
	env, err := config.EnvOverrides(rt.LookupEnv)
	if err != nil {
		writeLine(rt.Stderr, "invalid environment override: "+err.Error())
		return ExitInput
	}
	ex := explain.Build(f.config, res.File, explain.Options{Registry: f.registry, Repository: f.repository, Env: env})
	if f.digest != "" {
		if code := addDecision(b, &f, rt, res, &ex); code != ExitOK {
			return code
		}
	}
	render := func(w io.Writer) error { return output.RenderExplain(w, ex, f.renderOptions()) }
	if err := withOutput(f.common, func(fh io.Writer) error { return render(fh) }, func() error { return render(rt.Stdout) }); err != nil {
		writeLine(rt.Stderr, "explain: "+err.Error())
		return ExitInternal
	}
	return ExitOK
}

// explainSchedules reports when each tidekeeper workload of a rendered
// chart runs, registries managed twice (exit 30) and overlapping runs.
func explainSchedules(f explainFlags, rt Runtime) int {
	in := rt.Stdin
	if f.schedules != "-" {
		fh, err := os.Open(f.schedules) // #nosec G304 -- the operator's rendered manifests
		if err != nil {
			writeLine(rt.Stderr, "explain: "+err.Error())
			return ExitInput
		}
		defer func() { _ = fh.Close() }()
		in = fh
	} else if in == nil {
		in = os.Stdin
	}
	rep, err := explain.Schedules(in, rt.Clock.Now(), 3)
	if err != nil {
		writeLine(rt.Stderr, "explain: "+err.Error())
		return ExitInput
	}
	render := func(w io.Writer) error {
		if f.outputFormat == output.FormatTable {
			return explain.RenderSchedules(w, rep)
		}
		return output.JSON(w, rep, f.pretty)
	}
	if err := withOutput(f.common, func(fh io.Writer) error { return render(fh) }, func() error { return render(rt.Stdout) }); err != nil {
		writeLine(rt.Stderr, "explain: "+err.Error())
		return ExitInternal
	}
	if len(rep.Errors) > 0 {
		return ExitSemantic
	}
	return ExitOK
}

// addDecision computes the plan and attaches the narrated decision of --digest.
func addDecision(b Binary, f *explainFlags, rt Runtime, res validateResult, ex *explain.Explanation) int {
	if f.inventory == "" {
		writeLine(rt.Stderr, "explain: --digest needs --inventory-file")
		return ExitUsage
	}
	// explain never touches the network: the inventory always comes from a file.
	opts, code := f.load(rt.context(), b, f.common, rt, res.File, filepath.Dir(f.config), f.registry, slog.New(slog.DiscardHandler))
	if code != ExitOK {
		return code
	}
	p, err := plan.Build(opts)
	if err != nil {
		writeLine(rt.Stderr, "explain: "+err.Error())
		return ExitInternal
	}
	for i := range ex.Registries {
		if d := findItem(p, ex.Registries[i].Name, core.Digest(f.digest)); d != nil {
			ex.Registries[i].Decision = d
			return ExitOK
		}
	}
	writeLine(rt.Stderr, fmt.Sprintf("explain: digest %s not found in the inventory", f.digest))
	return ExitInput
}

func findItem(p plan.Plan, registry string, d core.Digest) *explain.Decision {
	for _, r := range p.Registries {
		if r.Name != registry {
			continue
		}
		for _, repo := range r.Repositories {
			for _, it := range repo.Items {
				if it.Digest == d {
					return &explain.Decision{Repository: repo.Name, Item: it, Steps: explain.Narrate(it)}
				}
			}
		}
	}
	return nil
}
