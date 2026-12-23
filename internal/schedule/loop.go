package schedule

import (
	"context"
	"log/slog"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
)

// Job is one scheduled run; it returns the run's exit code.
type Job func(ctx context.Context) int

// Sleep waits for d or until ctx is done (then it returns ctx.Err()).
type Sleep func(ctx context.Context, d time.Duration) error

// RealSleep waits on a timer.
func RealSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Loop runs job at every time the schedule fires, one run at a time (ADR
// 0041). Runs never overlap: fire times that pass while a run is still going
// are skipped, not queued. A signal while waiting returns 0; a signal during
// a run lets it stop cleanly and returns its exit code.
func Loop(ctx context.Context, s *Schedule, clk clock.Clock, sleep Sleep, job Job, log *slog.Logger) int {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	var last time.Time
	for {
		now := clk.Now()
		next := s.Next(now)
		if !last.IsZero() {
			if missed := countMissed(s, last, now); missed > 0 {
				log.Warn("previous run outlasted the schedule; missed runs skipped", "schedule", s.String(), "missed", missed)
			}
		}
		log.Info("next scheduled run", "schedule", s.String(), "at", next.Format(time.RFC3339))
		if err := sleep(ctx, next.Sub(now)); err != nil {
			log.Info("scheduler stopped while waiting")
			return 0
		}
		last = next
		start := clk.Now()
		code := job(ctx)
		log.Info("scheduled run finished", "exitCode", code, "duration", clk.Now().Sub(start).Round(time.Second).String())
		if ctx.Err() != nil {
			log.Info("scheduler stopped during a run")
			return code
		}
	}
}

// countMissed counts fire times strictly between the last run's fire time
// and now (bounded: it is only for a log line).
func countMissed(s *Schedule, last, now time.Time) int {
	n := 0
	for t := s.Next(last); t.Before(now) && n < 1000; t = s.Next(t) {
		n++
	}
	return n
}
