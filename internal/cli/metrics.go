package cli

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"runtime"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/buildinfo"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/logging"
	"github.com/eighthlayerlabs/tidekeeper/internal/metrics"
)

// runMetrics are the metrics of `run` (ADR 0051): one process, many runs.
type runMetrics struct{ r *metrics.Registry }

func newRunMetrics() *runMetrics {
	r := metrics.New()
	for _, d := range []struct {
		name, help string
		kind       metrics.Kind
	}{
		{"tidekeeper_build_info", "Build of the running binary.", metrics.Gauge},
		{"tidekeeper_runs_total", "Scheduled runs by result (ok, partial, failed, invalid-config, locked, interrupted).", metrics.Counter},
		{"tidekeeper_last_run_timestamp_seconds", "When the last run finished (Unix time).", metrics.Gauge},
		{"tidekeeper_last_run_duration_seconds", "How long the last run took.", metrics.Gauge},
		{"tidekeeper_last_run_exit_code", "Exit code of the last run (docs/reference/cli.md).", metrics.Gauge},
		{"tidekeeper_registry_runs_total", "Runs per registry by status (applied, nothing-to-do, not-authorized, failed, skipped-locked, interrupted).", metrics.Counter},
		{"tidekeeper_registry_last_success_timestamp_seconds", "When the registry last ran without failing (Unix time).", metrics.Gauge},
		{"tidekeeper_registry_actions_total", "Actions per registry by outcome (deleted, untagged, skipped-changed, failed, ...).", metrics.Counter},
		{"tidekeeper_registry_planned_actions", "Deletions and untags the last plan decided per registry.", metrics.Gauge},
		{"tidekeeper_registry_reclaimable_bytes", "Upper bound of the bytes the last plan would free per registry.", metrics.Gauge},
	} {
		r.Describe(d.name, d.help, d.kind)
	}
	r.Set("tidekeeper_build_info", 1, "version", buildinfo.Get().Version, "go_version", runtime.Version())
	return &runMetrics{r: r}
}

// observe records one run: its exit code and, when it got that far, its
// apply report (nil when it stopped before, e.g. an invalid configuration).
func (m *runMetrics) observe(started, finished time.Time, code int, report *apply.Report) {
	m.r.Add("tidekeeper_runs_total", 1, "result", runResult(code))
	m.r.Set("tidekeeper_last_run_timestamp_seconds", float64(finished.UnixMilli())/1000)
	m.r.Set("tidekeeper_last_run_duration_seconds", finished.Sub(started).Seconds())
	m.r.Set("tidekeeper_last_run_exit_code", float64(code))
	if report == nil {
		return
	}
	for _, reg := range report.Registries {
		m.r.Add("tidekeeper_registry_runs_total", 1, "registry", reg.Name, "status", reg.Status)
		switch reg.Status {
		case apply.StatusApplied, apply.StatusNothingToDo, apply.StatusNotAuthorized:
			m.r.Set("tidekeeper_registry_last_success_timestamp_seconds", float64(finished.UnixMilli())/1000, "registry", reg.Name)
		}
		for outcome, n := range reg.Counts {
			m.r.Add("tidekeeper_registry_actions_total", float64(n), "registry", reg.Name, "outcome", string(outcome))
		}
	}
	for _, reg := range report.Plan.Registries {
		for _, d := range []core.Decision{core.DecisionDelete, core.DecisionUntag} {
			m.r.Set("tidekeeper_registry_planned_actions", float64(reg.Summary.ByDecision[d]), "registry", reg.Name, "decision", string(d))
		}
		m.r.Set("tidekeeper_registry_reclaimable_bytes", float64(reg.Summary.ReclaimBytes), "registry", reg.Name)
	}
}

func runResult(code int) string {
	switch {
	case code == ExitOK:
		return "ok"
	case code == ExitPartial:
		return "partial"
	case code == ExitLocked:
		return "locked"
	case code == ExitInterrupted:
		return "interrupted"
	case code >= ExitInput && code <= 50:
		return "invalid-config"
	}
	return "failed"
}

// startMetrics serves the run's metrics on addr; none (nil) without addr.
func startMetrics(rt Runtime, addr string, log *slog.Logger) (*runMetrics, error) {
	if addr == "" {
		return nil, nil
	}
	m := newRunMetrics()
	return m, serveMetrics(rt.context(), addr, m, log)
}

// serveMetrics listens on addr (an error at once if it cannot) and serves
// /metrics until ctx ends.
func serveMetrics(ctx context.Context, addr string, m *runMetrics, log *slog.Logger) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/metrics", m.r.Handler())
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("metrics server stopped", logging.Err(err))
		}
	}()
	context.AfterFunc(ctx, func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	})
	log.Info("serving metrics", "address", ln.Addr().String(), "path", "/metrics")
	return nil
}
