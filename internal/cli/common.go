package cli

import (
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/logging"
	"github.com/eighthlayerlabs/tidekeeper/internal/output"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// stringList is a repeatable string flag.
type stringList []string

func (s *stringList) String() string     { return fmt.Sprint(*s) }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

// common are the flags shared by every command that reads a configuration.
type common struct {
	config, outputFormat, outputFile, logFormat, logLevel string
	apply, pretty, verbose                                bool
}

// register adds the common flags to fs, with defaults from the environment.
// Output defaults to JSON (ADR 0022).
func (c *common) register(fs *flag.FlagSet, rt Runtime) {
	fs.StringVar(&c.config, "config", "", "configuration file (YAML or JSON)")
	fs.BoolVar(&c.apply, "apply", envBool(rt, "TIDEKEEPER_APPLY"), "second apply key (env TIDEKEEPER_APPLY)")
	fs.StringVar(&c.outputFormat, "output-format", output.FormatJSON, "json, table or markdown (plan)")
	fs.StringVar(&c.outputFile, "output-file", "", "write the result to this file instead of stdout")
	fs.BoolVar(&c.pretty, "pretty", false, "indent JSON output")
	fs.BoolVar(&c.verbose, "verbose", false, "table output: list every item")
	fs.StringVar(&c.logFormat, "log-format", envOr(rt, "TIDEKEEPER_LOG_FORMAT", logging.FormatJSON), "json or text")
	fs.StringVar(&c.logLevel, "log-level", envOr(rt, "TIDEKEEPER_LOG_LEVEL", "info"), "debug, info, warn, error")
}

func (c common) renderOptions() output.Options {
	return output.Options{Format: c.outputFormat, Pretty: c.pretty, Verbose: c.verbose}
}

func newFlagSet(name string, rt Runtime) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(rt.Stderr)
	return fs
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

// redactor collects every secret value the process reads (through
// newResolver) and removes it from logs, wherever it appears.
var redactor = logging.NewRedactor()

func newLogger(c common, rt Runtime) (*slog.Logger, error) {
	return logging.New(rt.Stderr, logging.Options{
		Format: c.logFormat, Level: c.logLevel, Service: envOr(rt, "DD_SERVICE", ""),
		Version: envOr(rt, "DD_VERSION", buildinfo.Get().Version), Env: envOr(rt, "DD_ENV", ""),
		Redactor: redactor, Color: rt.colorStderr,
	})
}

// providerEnv is what every adapter gets: secrets, the logger and the
// User-Agent.
func providerEnv(secrets auth.Resolver, log *slog.Logger) providers.Env {
	return providers.Env{Secrets: secrets, Logger: log, UserAgent: "tidekeeper/" + buildinfo.Get().Version}
}

// newResolver reads secrets and registers their values with the redactor.
func newResolver(rt Runtime, baseDir string) auth.Resolver {
	r := auth.NewResolver(rt.LookupEnv, baseDir)
	r.Observe = func(v string) { redactor.Add(v) }
	return r
}

// validateConfig runs phases 1-5 for this binary.
func validateConfig(b Binary, c common, rt Runtime, registry string) validate.Result {
	var outputs []string
	if c.outputFile != "" {
		outputs = append(outputs, c.outputFile)
	}
	return validate.Run(validate.Options{
		Path: c.config, Providers: b.Providers, Apply: c.apply, Registry: registry,
		OutputFiles: outputs, LookupEnv: rt.LookupEnv, Stat: os.Stat,
	})
}

// withOutput calls write with stdout or the --output-file, redacted like
// stdout.
func withOutput(c common, write func(w io.Writer) error, fallback func() error) error {
	if c.outputFile == "" {
		return fallback()
	}
	fh, err := os.Create(c.outputFile) // #nosec G304 -- operator-chosen output path
	if err != nil {
		return err
	}
	w := logging.NewWriter(fh, redactor)
	if err := write(w); err != nil {
		_ = fh.Close()
		return err
	}
	if err := w.Flush(); err != nil {
		_ = fh.Close()
		return err
	}
	return fh.Close()
}
