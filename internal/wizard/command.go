package wizard

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// Exit codes (ADR 0016).
const (
	exitOK       = 0
	exitInternal = 1
	exitUsage    = 2
	exitInvalid  = 30
)

// Command runs the wizard: interactive on a terminal, or from an answer
// file with -answers. It writes the configuration and the setup steps
// only when the configuration passes validation phases 1-4.
func Command(name string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet(name, flag.ContinueOnError)
	fl.SetOutput(stderr)
	answers := fl.String("answers", "", "answer file (YAML): no questions are asked")
	output := fl.String("output", "tidekeeper.yaml", "configuration file to write")
	steps := fl.String("steps", "", "setup steps file to write (default: <output without .yaml>.setup.md)")
	force := fl.Bool("force", false, "overwrite existing files")
	if err := fl.Parse(args); err != nil {
		return exitUsage
	}
	if *steps == "" {
		*steps = strings.TrimSuffix(strings.TrimSuffix(*output, ".yaml"), ".yml") + ".setup.md"
	}
	var a Answers
	var err error
	if *answers != "" {
		_, _ = fmt.Fprintln(stderr, Disclaimer)
		a, err = LoadAnswers(*answers)
	} else {
		a, err = Interview(stdin, stdout)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitUsage
	}
	return write(name, a, *output, *steps, *force, stdout, stderr)
}

func write(name string, a Answers, output, steps string, force bool, stdout, stderr io.Writer) int {
	f, err := Build(a)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitInvalid
	}
	rendered, err := Render(f)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitInternal
	}
	rep, err := Validate(f, rendered, output)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: validate: %v\n", name, err)
		return exitInternal
	}
	if failed := Failed(rep); len(failed) > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: the generated configuration does not validate; nothing written:\n", name)
		for _, c := range failed {
			_, _ = fmt.Fprintf(stderr, "  %s %s: %s\n", c.Code, c.Path, c.Message)
		}
		return exitInvalid
	}
	guide, err := Steps(a, output)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", name, err)
		return exitInternal
	}
	for _, w := range []struct {
		path string
		body []byte
	}{{output, rendered}, {steps, []byte(guide)}} {
		if err := writeFile(w.path, w.body, force); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", name, err)
			return exitUsage
		}
	}
	_, _ = fmt.Fprintf(stdout, "\nWrote %s (validated: phases 1-4) and %s.\nNext: follow %s, then run\n  %s preflight --config %s\n  %s plan --config %s --output-format table\n",
		output, steps, steps, binaryName(a.Provider), output, binaryName(a.Provider), output)
	return exitOK
}

// writeFile refuses to overwrite unless forced.
func writeFile(path string, body []byte, force bool) error {
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if !force {
		flags |= os.O_EXCL
	}
	f, err := os.OpenFile(path, flags, 0o644) // #nosec G304,G302 -- the operator's -output/-steps; a config holds no secrets
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s exists (use -force to overwrite)", path)
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(body); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
