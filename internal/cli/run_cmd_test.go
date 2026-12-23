package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
)

// steppingClock advances when the scheduler sleeps; it cancels the run
// after `stopAfter` sleeps (a signal while waiting).
type steppingClock struct {
	now       time.Time
	sleeps    int
	stopAfter int
	cancel    context.CancelFunc
}

func (c *steppingClock) Now() time.Time { return c.now }

func (c *steppingClock) Sleep(ctx context.Context, d time.Duration) error {
	if c.sleeps++; c.sleeps > c.stopAfter {
		c.cancel()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.now = c.now.Add(d)
	return nil
}

func TestRunAppliesOnSchedule(t *testing.T) {
	b, deleted := applyBinary(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The fake registry's clock says 2026-12-17 12:00: stay within the skew limit.
	clk := &steppingClock{now: time.Date(2026, 12, 17, 11, 58, 30, 0, time.UTC), stopAfter: 2, cancel: cancel}
	var out, errb bytes.Buffer
	rt := Runtime{
		Stdout: &out, Stderr: &errb, Clock: clk, Sleep: clk.Sleep, Context: ctx,
		LookupEnv: fixtureEnv(map[string]string{"XDG_STATE_HOME": t.TempDir()}),
	}
	code := RunWith(b, []string{"run", "--config", fixtures + "config.yaml", "--registry", "main", "--apply", "--schedule", "* * * * *"}, rt)
	if code != ExitOK {
		t.Fatalf("exit %d\n%s", code, errb.String())
	}
	var times []string
	dec := json.NewDecoder(&out)
	for dec.More() {
		var r apply.Report
		if err := dec.Decode(&r); err != nil {
			t.Fatal(err)
		}
		if r.Registries[0].Status != apply.StatusApplied {
			t.Fatalf("%+v", r.Registries)
		}
		times = append(times, r.ReferenceTime.Format("15:04:05"))
	}
	if strings.Join(times, " ") != "11:59:00 12:00:00" || len(*deleted) == 0 {
		t.Fatalf("runs at %v, deleted %v\n%s", times, *deleted, errb.String())
	}
	if !strings.Contains(errb.String(), "scheduler stopped while waiting") {
		t.Fatalf("logs:\n%s", errb.String())
	}
}

func TestRunUsageErrors(t *testing.T) {
	b, _ := applyBinary(t)
	for _, args := range [][]string{
		{"run"},
		{"run", "--config", fixtures + "config.yaml"},                             // no schedule anywhere
		{"run", "--config", fixtures + "config.yaml", "--schedule", "61 * * * *"}, // invalid
		{"run", "--config", fixtures + "config.yaml", "--schedule", "@daily", "--plan-file", "p.json"},
	} {
		if _, _, code := runApplyCLI(t, b, t.TempDir(), args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

func TestScheduleFor(t *testing.T) {
	if _, err := scheduleFor("@daily", "@hourly"); err == nil || !strings.Contains(err.Error(), "keep one") {
		t.Fatal(err)
	}
	if s, err := scheduleFor("", "@hourly"); err != nil || s.String() != "@hourly" {
		t.Fatal(s, err)
	}
}
