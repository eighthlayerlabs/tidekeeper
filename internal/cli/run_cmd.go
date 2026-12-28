package cli

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"

	"github.com/eighthlayerlabs/tidekeeper/internal/schedule"
)

// runScheduled is `run`: apply on a cron schedule, one run at a time (ADR
// 0006, 0041). The schedule comes from --schedule or the file's schedule,
// never both. Every run reads and validates the configuration again, so an
// updated ConfigMap applies without a restart and a broken one only skips
// that run; the schedule is read once, so changing it needs a restart. Without both keys each run is a plan.
func runScheduled(b Binary, args []string, rt Runtime) int {
	var c common
	var registry, spec, heartbeatFile, metricsAddr string
	fs := newFlagSet("run", rt)
	c.register(fs, rt)
	fs.StringVar(&registry, "registry", "", "run only this registry")
	fs.StringVar(&spec, "schedule", "", "cron expression (5 fields, @daily..., CRON_TZ=Zone prefix); default: the file's schedule")
	fs.StringVar(&heartbeatFile, "heartbeat-file", "", "keep this file fresh for a liveness probe (see the health subcommand)")
	fs.StringVar(&metricsAddr, "metrics-addr", "", "serve Prometheus metrics at http://<addr>/metrics, e.g. :9090 (ADR 0051)")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if c.config == "" {
		writeLine(rt.Stderr, "run: "+errNoConfig.Error())
		return ExitUsage
	}
	log, err := newLogger(c, rt)
	if err != nil {
		writeLine(rt.Stderr, "run: "+err.Error())
		return ExitUsage
	}
	res := validateConfig(b, c, rt, registry)
	if res.Report.Failed() {
		log.Error("configuration is invalid; scheduler not started", "exitCode", res.Report.ExitCode)
		_ = writeReport(c, rt, res.Report)
		return res.Report.ExitCode
	}
	sched, err := scheduleFor(spec, res.File.Schedule)
	if err != nil {
		writeLine(rt.Stderr, "run: "+err.Error())
		return ExitUsage
	}
	sleep := rt.Sleep
	if sleep == nil {
		sleep = schedule.RealSleep
	}
	m, err := startMetrics(rt, metricsAddr, log)
	if err != nil {
		writeLine(rt.Stderr, "run: metrics: "+err.Error())
		return ExitUsage
	}
	job, err := withHeartbeat(scheduledJob(b, c, rt, registry, m, log), heartbeatFile, rt)
	if err != nil {
		writeLine(rt.Stderr, "run: heartbeat: "+err.Error())
		return ExitUsage
	}
	log.Info("scheduler started", "schedule", sched.String(), "apply", c.apply)
	return schedule.Loop(rt.context(), sched, rt.Clock, sleep, job, log)
}

// withHeartbeat marks each run in the heartbeat file, when one is set.
func withHeartbeat(job schedule.Job, file string, rt Runtime) (schedule.Job, error) {
	if file == "" {
		return job, nil
	}
	hb, err := startHeartbeat(rt.context(), file, rt.Clock.Now)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) int {
		hb.set("running")
		defer hb.set("idle")
		return job(ctx)
	}, nil
}

func scheduleFor(flag, file string) (*schedule.Schedule, error) {
	switch {
	case flag != "" && file != "":
		return nil, errors.New("schedule set both in --schedule and in the configuration; keep one")
	case flag == "" && file == "":
		return nil, errors.New("no schedule: pass --schedule or set schedule in the configuration")
	case flag != "":
		return schedule.Parse(flag)
	}
	return schedule.Parse(file)
}

// scheduledJob validates the configuration again and applies it.
// scheduledJob is one run; with m, its result is recorded as metrics.
func scheduledJob(b Binary, c common, rt Runtime, registry string, m *runMetrics, log *slog.Logger) schedule.Job {
	return func(context.Context) int {
		started := time.Now()
		code, report := runOnce(b, c, rt, registry, log)
		if m != nil {
			m.observe(started, time.Now(), code, report)
		}
		return code
	}
}

func runOnce(b Binary, c common, rt Runtime, registry string, log *slog.Logger) (int, *apply.Report) {
	res := validateConfig(b, c, rt, registry)
	if res.Report.Failed() {
		log.Error("configuration is invalid; this run is skipped", "exitCode", res.Report.ExitCode)
		_ = writeReport(c, rt, res.Report)
		return res.Report.ExitCode, nil
	}
	return applyValidated(b, c, planInputs{}, rt, res.File, registry, "", log)
}
