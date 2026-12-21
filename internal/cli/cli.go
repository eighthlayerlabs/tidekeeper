// Package cli dispatches tidekeeper subcommands with the standard library's
// flag package (ADR 0020). Subcommands arrive with their phases (docs/design.md).
package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
)

// Exit codes shared by every binary (ADR 0016).
const (
	ExitOK       = 0
	ExitInternal = 1
	ExitUsage    = 2
	ExitInput    = 10
	ExitSemantic = 30
	ExitRegistry = 60
	ExitPartial  = 80
)

// Runtime holds the process environment so commands can be tested without
// touching the real one.
type Runtime struct {
	Stdout, Stderr io.Writer
	LookupEnv      func(string) (string, bool)
	Clock          clock.Clock
}

// Run executes the command line with the real environment and returns the exit code.
func Run(binary string, args []string, stdout, stderr io.Writer) int {
	return RunWith(binary, args, Runtime{Stdout: stdout, Stderr: stderr, LookupEnv: os.LookupEnv, Clock: clock.Real{}})
}

// RunWith executes the command line with an explicit runtime.
func RunWith(binary string, args []string, rt Runtime) int {
	if len(args) == 0 {
		printUsage(binary, rt.Stderr)
		return ExitUsage
	}
	switch args[0] {
	case "version", "--version", "-version":
		return printVersion(rt.Stdout)
	case "help", "--help", "-h":
		printUsage(binary, rt.Stdout)
		return ExitOK
	case "plan":
		return runPlan(binary, args[1:], rt)
	default:
		writeLine(rt.Stderr, fmt.Sprintf("%s: unknown or not yet implemented subcommand %q", binary, args[0]))
		printUsage(binary, rt.Stderr)
		return ExitUsage
	}
}

// printVersion writes build metadata as JSON, the default output format (ADR 0022).
func printVersion(w io.Writer) int {
	enc := json.NewEncoder(w)
	if err := enc.Encode(buildinfo.Get()); err != nil {
		return ExitInternal
	}
	return ExitOK
}

// printUsage prints the available subcommands.
func printUsage(binary string, w io.Writer) {
	writeLine(w, fmt.Sprintf("Usage: %s <subcommand> [flags]\n\nSubcommands:\n"+
		"  plan      compute a plan (no deletion)\n"+
		"  version   print build information\n", binary))
	writeLine(w, "tidekeeper is provided \"AS IS\", without warranties (Apache-2.0 sections 7 and 8).")
}

// writeLine writes s and a newline. Errors are deliberately ignored: this is
// best-effort diagnostic output and there is nowhere else to report the failure.
func writeLine(w io.Writer, s string) {
	_, _ = io.WriteString(w, s+"\n")
}
