package schedule

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// fakeTime is a clock whose sleeps advance it instantly.
type fakeTime struct{ now time.Time }

func (f *fakeTime) Now() time.Time { return f.now }

func (f *fakeTime) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d > 0 {
		f.now = f.now.Add(d)
	}
	return nil
}

func TestLoopFiresOnScheduleWithoutOverlap(t *testing.T) {
	ft := &fakeTime{now: utc("2026-12-23 10:07")}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var runs []string
	var logs bytes.Buffer
	job := func(context.Context) int {
		runs = append(runs, ft.now.Format("15:04"))
		if len(runs) == 2 {
			ft.now = ft.now.Add(40 * time.Minute) // a long run: skips two fire times
		}
		if len(runs) == 4 {
			cancel()
		}
		return 0
	}
	code := Loop(ctx, mustParse(t, "*/15 * * * *"), ft, ft.Sleep, job, slog.New(slog.NewTextHandler(&logs, nil)))
	if code != 0 || strings.Join(runs, " ") != "10:15 10:30 11:15 11:30" {
		t.Fatalf("code %d runs %v", code, runs)
	}
	if !strings.Contains(logs.String(), "missed=2") {
		t.Fatalf("missed runs must be logged:\n%s", logs.String())
	}
}

func TestLoopSignalWhileWaitingReturnsZero(t *testing.T) {
	ft := &fakeTime{now: utc("2026-12-23 10:07")}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ran := false
	if code := Loop(ctx, mustParse(t, "@hourly"), ft, ft.Sleep, func(context.Context) int { ran = true; return 0 }, nil); code != 0 || ran {
		t.Fatalf("code %d ran %v", code, ran)
	}
}

func TestLoopSignalDuringRunReturnsItsCode(t *testing.T) {
	ft := &fakeTime{now: utc("2026-12-23 10:07")}
	ctx, cancel := context.WithCancel(context.Background())
	job := func(context.Context) int { cancel(); return 91 }
	if code := Loop(ctx, mustParse(t, "@hourly"), ft, ft.Sleep, job, nil); code != 91 {
		t.Fatalf("code %d", code)
	}
}

func TestLoopKeepsRunningAfterFailedRuns(t *testing.T) {
	ft := &fakeTime{now: utc("2026-12-23 10:07")}
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	job := func(context.Context) int {
		n++
		if n == 3 {
			cancel()
		}
		return 30 // e.g. an invalid configuration: the next run tries again
	}
	if code := Loop(ctx, mustParse(t, "@hourly"), ft, ft.Sleep, job, nil); code != 30 || n != 3 {
		t.Fatalf("code %d runs %d", code, n)
	}
}

func TestRealSleep(t *testing.T) {
	if err := RealSleep(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RealSleep(ctx, time.Hour); err == nil {
		t.Fatal("a cancelled sleep must return the context error")
	}
	if err := RealSleep(ctx, 0); err == nil {
		t.Fatal("zero sleep still reports cancellation")
	}
}
