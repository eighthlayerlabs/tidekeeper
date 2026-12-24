package apply

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// Target is what execution needs from a registry adapter.
type Target interface {
	Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error)
	Untag(ctx context.Context, repo, tag string) (providers.Outcome, error)
	ResolveTag(ctx context.Context, repo, tag string) (core.Digest, error)
	// ManifestExists reports whether a digest is still in the repository
	// (the subject of a referrer about to be deleted).
	ManifestExists(ctx context.Context, repo string, digest core.Digest) (bool, error)
}

// DefaultGrace lets an in-flight request finish after a signal (ADR 0027).
const DefaultGrace = 10 * time.Second

// Options tune execution.
type Options struct {
	Logger   *slog.Logger
	Registry string
	// Grace bounds an in-flight request once ctx is cancelled (default 10s).
	Grace time.Duration
}

// Execution is the outcome of executing one registry's actions.
type Execution struct {
	Results []Result
	// Stopped is set when the registry stopped early (permission denied).
	Stopped error
	// Interrupted: ctx was cancelled; remaining actions were not run.
	Interrupted bool
}

// Execute runs the actions sequentially. Before each one it checks ctx (no
// new action after a signal) and revalidates the tags against the registry;
// a changed digest is skipped. The first permission error stops the
// registry (ADR 0013); other errors fail that action only.
func Execute(ctx context.Context, t Target, actions []Action, o Options) Execution {
	log := o.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	var ex Execution
	for i, a := range actions {
		if ctx.Err() != nil {
			ex.Interrupted = true
			ex.Results = append(ex.Results, notRun(actions[i:], stopReason(ctx))...)
			return ex
		}
		res := runOne(ctx, t, a, o)
		ex.Results = append(ex.Results, res.Result)
		log.Info("apply action", "registry", o.Registry, "repository", a.Repository, "digest", a.Digest,
			"kind", a.Kind, "outcome", res.Outcome, "message", res.Message)
		if res.Outcome == OutcomeFailed && errors.Is(res.err, providers.ErrDenied) {
			ex.Stopped = fmt.Errorf("permission denied on %s@%s: %w", a.Repository, a.Digest, res.err)
			ex.Results = append(ex.Results, notRun(actions[i+1:], "registry stopped after a permission error")...)
			return ex
		}
	}
	return ex
}

type outcomeErr struct {
	Result
	err error
}

// runOne revalidates and executes one action with a context that survives
// a signal for the grace period, so the in-flight request can finish.
func runOne(ctx context.Context, t Target, a Action, o Options) outcomeErr {
	grace := o.Grace
	if grace <= 0 {
		grace = DefaultGrace
	}
	opCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(grace, cancel) })
	defer stop()

	if msg, err := revalidate(opCtx, t, a); err != nil || msg != "" {
		if err != nil {
			return failed(a, err)
		}
		return outcomeErr{Result: Result{Action: a, Outcome: OutcomeChanged, Message: msg}}
	}
	switch a.Kind {
	case KindDelete:
		out, err := t.Delete(opCtx, a.Repository, a.Digest)
		if err != nil {
			return failed(a, err)
		}
		return outcomeErr{Result: Result{Action: a, Outcome: outcomeOf(out)}}
	default:
		return untag(opCtx, t, a)
	}
}

// untag removes each tag; the first error fails the action.
func untag(ctx context.Context, t Target, a Action) outcomeErr {
	removed := false
	for _, tag := range a.Tags {
		out, err := t.Untag(ctx, a.Repository, tag)
		if err != nil {
			return failed(a, err)
		}
		removed = removed || out == providers.Untagged
	}
	if !removed {
		return outcomeErr{Result: Result{Action: a, Outcome: OutcomeNoOp}}
	}
	return outcomeErr{Result: Result{Action: a, Outcome: OutcomeUntag}}
}

// revalidate checks that a referrer's subject is gone (ADR 0048) and that
// every planned tag still points to the digest. It returns a message when
// the state changed (a tag moved or gone, the repository gone): the action
// is skipped-changed. A registry that cannot answer is an error: the action
// fails, so the run reports it and the next run tries again.
func revalidate(ctx context.Context, t Target, a Action) (string, error) {
	if a.Kind == KindDelete && a.Subject != "" {
		switch ok, err := t.ManifestExists(ctx, a.Repository, a.Subject); {
		case err != nil:
			return "", fmt.Errorf("check subject %s: %w", a.Subject, err)
		case ok:
			return fmt.Sprintf("subject %s still exists; referrer kept", a.Subject), nil
		}
	}
	for _, tag := range a.Tags {
		d, err := t.ResolveTag(ctx, a.Repository, tag)
		switch {
		case errors.Is(err, providers.ErrNotFound) || errors.Is(err, providers.ErrRepositoryNotFound):
			return fmt.Sprintf("tag %s no longer exists", tag), nil
		case err != nil:
			return "", fmt.Errorf("revalidate tag %s: %w", tag, err)
		case d != a.Digest:
			return fmt.Sprintf("tag %s now points to %s", tag, d), nil
		}
	}
	return "", nil
}

func failed(a Action, err error) outcomeErr {
	return outcomeErr{Result: Result{Action: a, Outcome: OutcomeFailed, Message: err.Error()}, err: err}
}

func outcomeOf(o providers.Outcome) Outcome {
	switch o {
	case providers.Deleted:
		return OutcomeDeleted
	case providers.Untagged:
		return OutcomeUntag
	}
	return OutcomeNoOp
}

func stopReason(ctx context.Context) string {
	if errors.Is(context.Cause(ctx), ErrLockLost) {
		return "registry lock lost"
	}
	return "interrupted by a signal"
}

func notRun(as []Action, msg string) []Result {
	out := make([]Result, 0, len(as))
	for _, a := range as {
		out = append(out, Result{Action: a, Outcome: OutcomeNotRun, Message: msg})
	}
	return out
}
