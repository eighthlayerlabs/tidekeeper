package cli

import (
	"context"
	"errors"
	"log/slog"

	"github.com/eighthlayerlabs/tidekeeper/internal/schedule"
)

// runScheduled is `run`: apply on a cron schedule, one run at a time (ADR
// 0006, 0041). The schedule comes from --schedule or the file's schedule,
// never both. Every run reads and validates the configuration again, so an
// updated ConfigMap applies without a restart and a broken one only skips
// that run. Without both keys each run is a plan.
func runScheduled(b Binary, args []string, rt Runtime) int {
	var c common
	var registry, spec string
	fs := newFlagSet("run", rt)
	c.register(fs, rt)
	fs.StringVar(&registry, "registry", "", "run only this registry")
	fs.StringVar(&spec, "schedule", "", "cron expression (5 fields, @daily..., CRON_TZ=Zone prefix); default: the file's schedule")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if c.config == "" {
		writeLine(rt.Stderr, "run: --config is required")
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
	log.Info("scheduler started", "schedule", sched.String(), "apply", c.apply)
	return schedule.Loop(rt.context(), sched, rt.Clock, sleep, scheduledJob(b, c, rt, registry, log), log)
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
func scheduledJob(b Binary, c common, rt Runtime, registry string, log *slog.Logger) schedule.Job {
	return func(context.Context) int {
		res := validateConfig(b, c, rt, registry)
		if res.Report.Failed() {
			log.Error("configuration is invalid; this run is skipped", "exitCode", res.Report.ExitCode)
			_ = writeReport(c, rt, res.Report)
			return res.Report.ExitCode
		}
		return applyValidated(b, c, planInputs{}, rt, res.File, registry, "", log)
	}
}
