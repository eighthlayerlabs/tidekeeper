package apply

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/x/par"
)

// DefaultPlanMaxAge rejects reviewed plans older than this (ADR 0010).
const DefaultPlanMaxAge = 24 * time.Hour

// Registry statuses in the report.
const (
	StatusApplied       = "applied"
	StatusNothingToDo   = "nothing-to-do"
	StatusNotAuthorized = "not-authorized"
	StatusLocked        = "skipped-locked"
	StatusFailed        = "failed"
	StatusInterrupted   = "interrupted"
)

// ErrLocked is returned by a Locker when another run holds the registry.
var ErrLocked = errors.New("registry lock held by another run")

// ErrLockLost is the cancellation cause of a held context whose lock could
// not be kept (for example, a Lease that another run took over).
var ErrLockLost = errors.New("registry lock lost")

// Locker serializes runs per registry (ADR 0015). Acquire returns a context
// that stays valid while the lock is held (cancelled with ErrLockLost when
// it is lost), a release function, ErrLocked when busy, or another error.
type Locker interface {
	Acquire(ctx context.Context, provider, endpoint string) (held context.Context, release func(), err error)
}

// RunOptions are the inputs of an apply run.
type RunOptions struct {
	Fresh    plan.Plan
	Reviewed *plan.Plan // nil: apply the fresh plan
	// Open returns the adapter of a registry by name.
	Open        func(name string) (Target, error)
	Lock        Locker
	Concurrency int
	Logger      *slog.Logger
	Grace       time.Duration
}

// Report is the apply document: what was done per registry, plus the fresh
// plan it was computed from.
type Report struct {
	SchemaVersion    int              `json:"schemaVersion"`
	Mode             string           `json:"mode"`
	ReferenceTime    time.Time        `json:"referenceTime"`
	ConfigHash       string           `json:"configHash"`
	PlanHash         string           `json:"planHash"`
	ReviewedPlanHash string           `json:"reviewedPlanHash,omitempty"`
	Disclaimer       string           `json:"disclaimer"`
	Interrupted      bool             `json:"interrupted"`
	Registries       []RegistryReport `json:"registries"`
	Plan             plan.Plan        `json:"plan"`
}

// RegistryReport is the outcome of one registry.
type RegistryReport struct {
	Name    string          `json:"name"`
	Status  string          `json:"status"`
	Message string          `json:"message,omitempty"`
	Counts  map[Outcome]int `json:"counts"`
	Results []Result        `json:"results"`
}

// CheckReviewed verifies a reviewed plan before any action (phase 7): its
// own hash, that it is a plan of the same configuration and provider, and
// its age against the fresh plan's reference time.
func CheckReviewed(reviewed, fresh plan.Plan, maxAge time.Duration) error {
	h, err := plan.Hash(reviewed)
	switch {
	case err != nil:
		return err
	case h != reviewed.PlanHash:
		return fmt.Errorf("plan file hash mismatch (%s, content hashes to %s): the file was modified", reviewed.PlanHash, h)
	case reviewed.Mode != "plan":
		return fmt.Errorf("plan file mode is %q, want \"plan\"", reviewed.Mode)
	case reviewed.Provider != fresh.Provider:
		return fmt.Errorf("plan file is for provider %s, the configuration for %s", reviewed.Provider, fresh.Provider)
	case reviewed.ConfigHash != fresh.ConfigHash:
		return errors.New("plan file was computed from a different configuration (config hash differs)")
	}
	age := fresh.ReferenceTime.Sub(reviewed.ReferenceTime)
	switch {
	case age < 0:
		return fmt.Errorf("plan file reference time %s is in the future", reviewed.ReferenceTime.Format(time.RFC3339))
	case age > maxAge:
		return fmt.Errorf("plan file is %s old (planMaxAge %s): plan again and review", age, maxAge)
	}
	return nil
}

// Run applies every registry of the fresh plan, at most Concurrency at a
// time. A registry failure never stops the others.
func Run(ctx context.Context, o RunOptions) Report {
	r := Report{
		SchemaVersion: plan.SchemaVersion, Mode: "apply", ReferenceTime: o.Fresh.ReferenceTime,
		ConfigHash: o.Fresh.ConfigHash, PlanHash: o.Fresh.PlanHash, Disclaimer: plan.Disclaimer, Plan: o.Fresh,
		Registries: make([]RegistryReport, len(o.Fresh.Registries)),
	}
	if o.Reviewed != nil {
		r.ReviewedPlanHash = o.Reviewed.PlanHash
	}
	_ = par.Each(context.WithoutCancel(ctx), len(o.Fresh.Registries), max(o.Concurrency, 1), func(_ context.Context, i int) error {
		r.Registries[i] = applyRegistry(ctx, o, o.Fresh.Registries[i])
		return nil
	})
	for _, reg := range r.Registries {
		r.Interrupted = r.Interrupted || reg.Status == StatusInterrupted
	}
	return r
}

func applyRegistry(ctx context.Context, o RunOptions, fresh plan.Registry) RegistryReport {
	rep := RegistryReport{Name: fresh.Name, Counts: map[Outcome]int{}}
	switch {
	case fresh.Status != plan.StatusOK:
		return rep.finish(StatusFailed, "not planned: "+reasonOf(fresh))
	case !fresh.Apply.Authorized:
		return rep.finish(StatusNotAuthorized, strings.Join(append(fresh.Apply.MissingKeys, fresh.Apply.BlockedBy...), "; "))
	}
	var reviewed *plan.Registry
	if o.Reviewed != nil {
		if reviewed = findRegistry(*o.Reviewed, fresh.Name); reviewed == nil {
			return rep.finish(StatusFailed, "registry not in the reviewed plan")
		}
	}
	actions, skipped := Select(fresh, reviewed)
	rep.Results = skipped
	if len(actions) == 0 {
		return rep.finish(StatusNothingToDo, "")
	}
	if ctx.Err() != nil {
		rep.Results = append(rep.Results, notRun(actions, "interrupted by a signal")...)
		return rep.finish(StatusInterrupted, "")
	}
	held, release, err := o.Lock.Acquire(ctx, o.Fresh.Provider, fresh.Endpoint)
	switch {
	case errors.Is(err, ErrLocked):
		return rep.finish(StatusLocked, err.Error())
	case err != nil:
		return rep.finish(StatusFailed, "lock: "+err.Error())
	}
	defer release()
	t, err := o.Open(fresh.Name)
	if err != nil {
		return rep.finish(StatusFailed, err.Error())
	}
	ex := Execute(held, t, actions, Options{Logger: o.Logger, Registry: fresh.Name, Grace: o.Grace})
	rep.Results = append(rep.Results, ex.Results...)
	return rep.finish(executionStatus(held, ex))
}

func executionStatus(held context.Context, ex Execution) (string, string) {
	switch {
	case ex.Interrupted && errors.Is(context.Cause(held), ErrLockLost):
		return StatusFailed, "registry lock lost; remaining actions not run"
	case ex.Interrupted:
		return StatusInterrupted, "interrupted by a signal"
	case ex.Stopped != nil:
		return StatusFailed, ex.Stopped.Error()
	}
	for _, r := range ex.Results {
		if r.Outcome == OutcomeFailed {
			return StatusFailed, "some actions failed"
		}
	}
	return StatusApplied, ""
}

func (r RegistryReport) finish(status, msg string) RegistryReport {
	r.Status, r.Message = status, msg
	if r.Results == nil {
		r.Results = []Result{}
	}
	for _, res := range r.Results {
		r.Counts[res.Outcome]++
	}
	return r
}

func findRegistry(p plan.Plan, name string) *plan.Registry {
	for i := range p.Registries {
		if p.Registries[i].Name == name {
			return &p.Registries[i]
		}
	}
	return nil
}

func reasonOf(r plan.Registry) string {
	if r.Reason == nil {
		return r.Status
	}
	return r.Reason.Message
}
