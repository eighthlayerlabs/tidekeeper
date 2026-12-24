package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHeartbeatAndHealth(t *testing.T) {
	now := time.Date(2026, 12, 24, 3, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	file := filepath.Join(t.TempDir(), "hb", "heartbeat")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	hb, err := startHeartbeat(ctx, file, clock)
	if err != nil {
		t.Fatal(err)
	}
	check := func(at time.Time) error { return checkBeat(file, at, time.Minute, time.Hour) }
	if err := check(now.Add(30 * time.Second)); err != nil {
		t.Errorf("fresh idle: %v", err)
	}
	if err := check(now.Add(2 * time.Minute)); err == nil || !strings.Contains(err.Error(), "stuck") {
		t.Errorf("stale: %v", err)
	}
	hb.set("running")
	now = now.Add(2 * time.Hour)
	_ = hb.write()
	if err := check(now); err == nil || !strings.Contains(err.Error(), "a run has lasted") {
		t.Errorf("long run: %v", err)
	}
	hb.set("idle")
	if err := check(now); err != nil {
		t.Errorf("idle again: %v", err)
	}
	var b beat
	raw, _ := os.ReadFile(file)
	if json.Unmarshal(raw, &b) != nil || b.State != "idle" {
		t.Errorf("file: %s", raw)
	}

	var out bytes.Buffer
	rt := Runtime{Stdout: &out, Stderr: &out, Clock: fixedClock{now}}
	if code := RunWith(Binary{Name: "tk"}, []string{"health", "--heartbeat-file", file}, rt); code != ExitOK {
		t.Errorf("health ok: %d %s", code, out.String())
	}
	rt.Clock = fixedClock{now.Add(time.Hour)}
	if code := RunWith(Binary{Name: "tk"}, []string{"health", "--heartbeat-file", file}, rt); code != ExitInternal {
		t.Errorf("health stale: %d", code)
	}
	if code := RunWith(Binary{Name: "tk"}, []string{"health"}, rt); code != ExitUsage {
		t.Errorf("no file: %d", code)
	}
	if code := RunWith(Binary{Name: "tk"}, []string{"health", "--heartbeat-file", file + ".missing"}, rt); code != ExitInternal {
		t.Errorf("missing file: %d", code)
	}
}

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }
