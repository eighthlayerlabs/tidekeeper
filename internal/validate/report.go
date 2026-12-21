// Package validate runs the validation phases that precede any action on a
// registry (spec 5.9): 1 input, 2 schema, 3 semantics, 4 credentials (offline)
// and 5 run coherence. Every check of a phase is collected; a failed phase
// stops the run with its exit code (ADR 0016).
package validate

// Status of a check or phase.
type Status string

// Statuses.
const (
	StatusOK      Status = "ok"
	StatusWarn    Status = "warn"
	StatusFail    Status = "fail"
	StatusSkipped Status = "skipped"
)

// Check is one validation result, located by configuration path when relevant.
type Check struct {
	Status  Status `json:"status"`
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// Phase groups the checks of one validation phase.
type Phase struct {
	Number int     `json:"number"`
	Name   string  `json:"name"`
	Status Status  `json:"status"`
	Checks []Check `json:"checks"`
}

// Report is the outcome of a validation run.
type Report struct {
	Config   string  `json:"config"`
	Status   Status  `json:"status"`
	ExitCode int     `json:"exitCode"`
	Phases   []Phase `json:"phases"`
}

// phaseNames in execution order.
var phaseNames = []string{"input", "schema", "semantics", "credentials", "coherence"}

// collector accumulates the checks of the phase being run.
type collector struct{ checks []Check }

func (c *collector) ok(code, path, msg string) {
	c.checks = append(c.checks, Check{Status: StatusOK, Code: code, Path: path, Message: msg})
}

func (c *collector) warn(code, path, msg string) {
	c.checks = append(c.checks, Check{Status: StatusWarn, Code: code, Path: path, Message: msg})
}

func (c *collector) fail(code, path, msg string) {
	c.checks = append(c.checks, Check{Status: StatusFail, Code: code, Path: path, Message: msg})
}

// status is fail if any check failed, warn if any warned, ok otherwise.
func status(checks []Check) Status {
	s := StatusOK
	for _, c := range checks {
		switch c.Status {
		case StatusFail:
			return StatusFail
		case StatusWarn:
			s = StatusWarn
		}
	}
	return s
}

// Failed reports whether the run must stop.
func (r Report) Failed() bool { return r.Status == StatusFail }
