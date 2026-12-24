package validate

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

// Options configure a validation run. Functions default to the real
// environment and file system; tests inject their own.
type Options struct {
	Path        string
	Providers   []string // providers this binary handles
	Apply       bool     // second apply key requested
	Registry    string   // when set, phases 4-5 only check this registry (its runtime environment)
	OutputFiles []string // files the run will write (phase 5)
	LookupEnv   func(string) (string, bool)
	Stat        func(string) (os.FileInfo, error)
}

// Result is the report plus, when phases 1-2 passed, the decoded file.
type Result struct {
	Report Report
	File   *config.File
}

// state carries what earlier phases produced to later ones.
type state struct {
	opts    Options
	doc     *config.Document
	file    *config.File
	baseDir string
	// clusters are the clusters in effect: inline, or loaded from
	// clustersFrom in phase 3 (phase 4 checks their credentials).
	clusters []config.Cluster
	// clustersAt prefixes their paths in messages.
	clustersAt string
}

// Run executes phases 1 to 5 in order, stopping at the first failure.
func Run(o Options) Result {
	o = withDefaults(o)
	st := &state{opts: o, baseDir: filepath.Dir(o.Path)}
	phases := []func(*state, *collector){phaseInput, phaseSchema, phaseSemantics, phaseCredentials, phaseCoherence}
	rep := Report{Config: o.Path, Status: StatusOK}
	for i, run := range phases {
		c := &collector{}
		run(st, c)
		ph := Phase{Number: i + 1, Name: phaseNames[i], Status: status(c.checks), Checks: c.checks}
		rep.Phases = append(rep.Phases, ph)
		if ph.Status == StatusFail {
			rep.Status, rep.ExitCode = StatusFail, (i+1)*10
			rep.Phases = append(rep.Phases, skipped(i+1)...)
			return Result{Report: rep}
		}
		if ph.Status == StatusWarn {
			rep.Status = StatusWarn
		}
	}
	return Result{Report: rep, File: st.file}
}

func withDefaults(o Options) Options {
	if o.LookupEnv == nil {
		o.LookupEnv = os.LookupEnv
	}
	if o.Stat == nil {
		o.Stat = os.Stat
	}
	return o
}

// skipped lists the phases after the failed one.
func skipped(after int) []Phase {
	var out []Phase
	for i := after; i < len(phaseNames); i++ {
		out = append(out, Phase{Number: i + 1, Name: phaseNames[i], Status: StatusSkipped, Checks: []Check{}})
	}
	return out
}

// phaseInput: file exists and is readable, bounded size, parses, no duplicate
// keys, supported version.
func phaseInput(st *state, c *collector) {
	doc, err := config.ReadDocument(st.opts.Path)
	if err != nil {
		for _, p := range problems(err) {
			c.fail("input", "", p)
		}
		return
	}
	st.doc = doc
	c.ok("input", "", "file read, parsed, no duplicate keys, version supported")
}

func problems(err error) []string {
	var le *config.LoadError
	if errors.As(err, &le) {
		return le.Problems
	}
	return []string{err.Error()}
}

// phaseSchema validates against the embedded JSON Schema and decodes strictly.
func phaseSchema(st *state, c *collector) {
	errs, err := config.ValidateSchema(st.doc)
	if err != nil {
		c.fail("schema", "", err.Error())
		return
	}
	for _, e := range errs {
		c.fail("schema", e.Path, e.Message)
	}
	if len(errs) > 0 {
		return
	}
	f, err := config.Decode(st.doc)
	if err != nil {
		c.fail("schema", "", err.Error())
		return
	}
	st.file = f
	c.ok("schema", "", "valid against config.v1.schema.json")
}
