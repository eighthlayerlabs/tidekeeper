package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// heartbeatEvery is how often `run --heartbeat-file` rewrites the file.
const heartbeatEvery = 30 * time.Second

// beat is the heartbeat file's content.
type beat struct {
	State   string    `json:"state"`   // idle or running
	Since   time.Time `json:"since"`   // when the state began
	Updated time.Time `json:"updated"` // last write
}

// heartbeat records the scheduler's state for the liveness probe of the
// chart's Deployment (ADR 0045): a writer goroutine keeps the file fresh
// while the process lives; the state says whether a run is going on and
// since when.
type heartbeat struct {
	path    string
	now     func() time.Time
	mu      sync.Mutex // guards b
	writeMu sync.Mutex // one write at a time
	b       beat
}

func startHeartbeat(ctx context.Context, path string, now func() time.Time) (*heartbeat, error) {
	h := &heartbeat{path: path, now: now, b: beat{State: "idle", Since: now()}}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	if err := h.write(); err != nil {
		return nil, err
	}
	go func() {
		t := time.NewTicker(heartbeatEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				_ = h.write()
			}
		}
	}()
	return h, nil
}

func (h *heartbeat) set(state string) {
	h.mu.Lock()
	h.b.State, h.b.Since = state, h.now()
	h.mu.Unlock()
	_ = h.write()
}

// write replaces the file atomically (a fresh temporary file, then rename),
// so a probe never reads half a file. The ticker and set() both write:
// writeMu serializes them.
func (h *heartbeat) write() error {
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	h.mu.Lock()
	h.b.Updated = h.now()
	raw, err := json.Marshal(h.b)
	h.mu.Unlock()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(h.path), ".heartbeat-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), h.path)
}

// runHealth is `health`: the liveness check of `run --heartbeat-file`.
// It fails when the file is stale (the process is stuck or gone) or a run
// has lasted longer than --max-run.
func runHealth(_ Binary, args []string, rt Runtime) int {
	var file string
	var stale, maxRun time.Duration
	fs := newFlagSet("health", rt)
	fs.StringVar(&file, "heartbeat-file", "", "file written by run --heartbeat-file")
	fs.DurationVar(&stale, "stale", 3*heartbeatEvery, "fail if the file is older than this")
	fs.DurationVar(&maxRun, "max-run", 2*time.Hour, "fail if one run lasts longer than this")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if file == "" {
		writeLine(rt.Stderr, "health: --heartbeat-file is required")
		return ExitUsage
	}
	if err := checkBeat(file, rt.Clock.Now(), stale, maxRun); err != nil {
		writeLine(rt.Stderr, "health: "+err.Error())
		return ExitInternal
	}
	return ExitOK
}

func checkBeat(file string, now time.Time, stale, maxRun time.Duration) error {
	raw, err := os.ReadFile(file) // #nosec G304 -- the probe's own --heartbeat-file
	if err != nil {
		return err
	}
	var b beat
	if err := json.Unmarshal(raw, &b); err != nil {
		return fmt.Errorf("heartbeat file: %w", err)
	}
	if age := now.Sub(b.Updated); age > stale {
		return fmt.Errorf("heartbeat is %s old (more than %s): the scheduler is stuck", age.Round(time.Second), stale)
	}
	if b.State == "running" && now.Sub(b.Since) > maxRun {
		return fmt.Errorf("a run has lasted %s (more than %s)", now.Sub(b.Since).Round(time.Second), maxRun)
	}
	return nil
}
