package cli

import (
	"errors"
	"io"
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/output"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// runValidate: phases 1-5, offline. The report goes to stdout (or --output-file).
func runValidate(b Binary, args []string, rt Runtime) int {
	var c common
	fs := newFlagSet("validate", rt)
	c.register(fs, rt, output.FormatJSON)
	var registry string
	fs.StringVar(&registry, "registry", "", "check the runtime environment (credentials) of this registry only")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if c.config == "" {
		writeLine(rt.Stderr, "validate: --config is required")
		return ExitUsage
	}
	res := validateConfig(b, c, rt, registry)
	if err := writeReport(c, rt, res.Report); err != nil {
		writeLine(rt.Stderr, "validate: "+err.Error())
		return ExitInternal
	}
	return res.Report.ExitCode
}

func writeReport(c common, rt Runtime, r validate.Report) error {
	render := func(w io.Writer) error { return output.RenderValidation(w, r, c.renderOptions()) }
	return withOutput(c, func(f *os.File) error { return render(f) }, func() error { return render(rt.Stdout) })
}

// errNoConfig is returned when a command needs --config.
var errNoConfig = errors.New("--config is required")
