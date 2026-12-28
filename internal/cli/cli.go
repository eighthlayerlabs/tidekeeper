// Package cli dispatches tidekeeper subcommands with the standard library's
// flag package (ADR 0020).
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/logging"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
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

// Binary identifies the executable, the providers it handles and the live
// adapters it links (a binary only links its own provider's adapter, ADR 0004).
type Binary struct {
	Name      string
	Providers []string
	Adapters  map[string]providers.Factory
	// Extra subcommands linked only into this binary (init, in the
	// all-in-one binary), so their code stays out of the others.
	Extra map[string]Extra
}

// Extra is a subcommand outside the core set.
type Extra struct {
	Summary string
	Run     func(args []string, stdin io.Reader, stdout, stderr io.Writer) int
}

// Runtime holds the process environment so commands can be tested without
// touching the real one.
type Runtime struct {
	Stdin          io.Reader // nil means os.Stdin
	Stdout, Stderr io.Writer
	LookupEnv      func(string) (string, bool)
	Clock          clock.Clock
	// Context is cancelled on SIGINT/SIGTERM; nil means context.Background().
	Context context.Context
	// Sleep waits between scheduled runs; nil means a real timer (run).
	Sleep func(ctx context.Context, d time.Duration) error
	// colorStderr: stderr is a terminal and NO_COLOR is unset, seen before
	// stderr is wrapped for redaction.
	colorStderr bool
}

// wantsColor reports whether text logs on w may be coloured: a terminal,
// and no NO_COLOR (https://no-color.org).
func wantsColor(w io.Writer, lookup func(string) (string, bool)) bool {
	if lookup != nil {
		if v, ok := lookup("NO_COLOR"); ok && v != "" {
			return false
		}
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

func (rt Runtime) context() context.Context {
	if rt.Context == nil {
		return context.Background()
	}
	return rt.Context
}

// Run executes the command line with the real environment and returns the
// exit code. SIGINT and SIGTERM cancel in-flight registry requests.
func Run(b Binary, args []string, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return RunWith(b, args, Runtime{Stdout: stdout, Stderr: stderr, LookupEnv: os.LookupEnv, Clock: clock.Real{}, Context: ctx})
}

// commands maps subcommands to their implementation.
var commands = map[string]func(Binary, []string, Runtime) int{
	"validate":  runValidate,
	"explain":   runExplain,
	"plan":      runPlan,
	"inventory": runInventory,
	"preflight": runPreflight,
	"collect":   runCollect,
	"apply":     runApply,
	"run":       runScheduled,
	"health":    runHealth,
}

// Commands lists the core subcommands, sorted (reference docs).
func Commands() []string {
	out := make([]string, 0, len(commands))
	for n := range commands {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// RunWith executes the command line with an explicit runtime.
func RunWith(b Binary, args []string, rt Runtime) int {
	if len(args) == 0 {
		printUsage(b, rt.Stderr)
		return ExitUsage
	}
	switch args[0] {
	case "version", "--version", "-version":
		return printVersion(rt.Stdout)
	case "help", "--help", "-h":
		printUsage(b, rt.Stdout)
		return ExitOK
	}
	if cmd, ok := commands[args[0]]; ok {
		// Every secret read during the command is redacted from its output,
		// logs and messages alike, not only from log attributes.
		rt.colorStderr = wantsColor(rt.Stderr, rt.LookupEnv)
		out, errw := logging.NewWriter(rt.Stdout, redactor), logging.NewWriter(rt.Stderr, redactor)
		rt.Stdout, rt.Stderr = out, errw
		defer func() { _, _ = out.Flush(), errw.Flush() }()
		return cmd(b, args[1:], rt)
	}
	if x, ok := b.Extra[args[0]]; ok {
		stdin := rt.Stdin
		if stdin == nil {
			stdin = os.Stdin
		}
		return x.Run(args[1:], stdin, rt.Stdout, rt.Stderr)
	}
	writeLine(rt.Stderr, fmt.Sprintf("%s: unknown subcommand %q", b.Name, args[0]))
	printUsage(b, rt.Stderr)
	return ExitUsage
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
func printUsage(b Binary, w io.Writer) {
	writeLine(w, fmt.Sprintf("Usage: %s <subcommand> [flags]\n\nProviders: %s\n\nSubcommands:\n"+
		"  validate  validation phases 1-5, offline\n"+
		"  explain   effective configuration and why a manifest gets its decision\n"+
		"  preflight phases 1-6: connectivity, credentials, repositories, permissions\n"+
		"  inventory list the registries and write the inventory (JSON)\n"+
		"  collect   read one cluster's usage; write or publish the snapshot\n"+
		"  plan      compute a plan (never deletes)\n"+
		"  apply     delete what a fresh plan (and --plan-file, if given) decides; needs both keys\n"+
		"  run       apply on a cron schedule (--schedule or the file's schedule), one run at a time\n"+
		"  health    liveness check of run --heartbeat-file\n"+
		"  version   print build information", b.Name, strings.Join(b.Providers, ", ")))
	names := make([]string, 0, len(b.Extra))
	for n := range b.Extra {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		writeLine(w, fmt.Sprintf("  %-9s %s", n, b.Extra[n].Summary))
	}
	writeLine(w, "")
	writeLine(w, "tidekeeper is provided \"AS IS\", without warranties (Apache-2.0 sections 7 and 8).")
}

// writeLine writes s and a newline. Errors are deliberately ignored: this is
// best-effort diagnostic output and there is nowhere else to report the failure.
func writeLine(w io.Writer, s string) {
	_, _ = io.WriteString(w, s+"\n")
}
