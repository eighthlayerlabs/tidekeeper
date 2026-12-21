// Package cli dispatches tidekeeper subcommands. In F1 it only implements
// `version`; the remaining subcommands arrive with their phases (see docs/design.md).
package cli

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
)

// Exit codes shared by every binary (ADR 0016).
const (
	ExitOK    = 0
	ExitUsage = 2
)

// Run executes the command line for a provider binary and returns the process exit code.
func Run(binary string, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(binary, stderr)
		return ExitUsage
	}
	switch args[0] {
	case "version", "--version", "-version":
		return printVersion(stdout)
	case "help", "--help", "-h":
		usage(binary, stdout)
		return ExitOK
	default:
		writeLine(stderr, fmt.Sprintf("%s: unknown or not yet implemented subcommand %q", binary, args[0]))
		usage(binary, stderr)
		return ExitUsage
	}
}

// printVersion writes build metadata as JSON, the default output format (ADR 0022).
func printVersion(w io.Writer) int {
	enc := json.NewEncoder(w)
	if err := enc.Encode(buildinfo.Get()); err != nil {
		return 1
	}
	return ExitOK
}

// usage prints the available subcommands.
func usage(binary string, w io.Writer) {
	writeLine(w, fmt.Sprintf("Usage: %s <subcommand> [flags]\n\nSubcommands:\n  version   print build information\n", binary))
	writeLine(w, "tidekeeper is provided \"AS IS\", without warranties (Apache-2.0 sections 7 and 8).")
}

// writeLine writes s and a newline. Errors are deliberately ignored: this is
// best-effort diagnostic output and there is nowhere else to report the failure.
func writeLine(w io.Writer, s string) {
	_, _ = io.WriteString(w, s+"\n")
}
