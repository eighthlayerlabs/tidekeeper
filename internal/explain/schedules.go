package explain

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/eighthlayerlabs/tidekeeper/internal/schedule"
)

// Annotations the chart sets on each scheduled workload (ADR 0045).
const (
	AnnotationRegistries = "tidekeeper.io/registries"
	AnnotationClusters   = "tidekeeper.io/clusters"
	AnnotationSchedule   = "tidekeeper.io/schedule" // Deployment running `run --schedule`
)

// overlapWindow: two runs over the same cluster closer than this overlap.
const overlapWindow = 30 * time.Minute

// ScheduledRun is one scheduled workload of a rendered chart.
type ScheduledRun struct {
	Kind       string      `json:"kind"`
	Name       string      `json:"name"`
	Schedule   string      `json:"schedule"`
	TimeZone   string      `json:"timeZone,omitempty"`
	Registries []string    `json:"registries"`
	Clusters   []string    `json:"clusters"`
	Next       []time.Time `json:"next"`
}

// ScheduleReport lists the runs and what collides.
type ScheduleReport struct {
	From     time.Time      `json:"from"`
	Runs     []ScheduledRun `json:"runs"`
	Errors   []string       `json:"errors,omitempty"`
	Warnings []string       `json:"warnings,omitempty"`
}

// Schedules reads `helm template` output and reports, for each CronJob (or
// scheduler Deployment) of tidekeeper, its next runs; registries managed by
// two workloads are errors (ADR 0006), runs over a shared cluster closer
// than 30 minutes within the next week are warnings.
func Schedules(manifests io.Reader, from time.Time, next int) (ScheduleReport, error) {
	rep := ScheduleReport{From: from}
	dec := yaml.NewDecoder(manifests)
	for {
		var doc workload
		err := dec.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return rep, fmt.Errorf("manifests: %w", err)
		}
		run, ok, err := doc.run(from, next)
		if err != nil {
			return rep, err
		}
		if ok {
			rep.Runs = append(rep.Runs, run)
		}
	}
	if len(rep.Runs) == 0 {
		return rep, errors.New("no tidekeeper CronJob or scheduler Deployment in the manifests (render them with helm template)")
	}
	sort.Slice(rep.Runs, func(i, j int) bool { return rep.Runs[i].Name < rep.Runs[j].Name })
	rep.Errors = sharedRegistries(rep.Runs)
	rep.Warnings = overlaps(rep.Runs, from)
	return rep, nil
}

// workload is the part of a manifest that matters here.
type workload struct {
	Kind     string `yaml:"kind"`
	Metadata struct {
		Name        string            `yaml:"name"`
		Annotations map[string]string `yaml:"annotations"`
	} `yaml:"metadata"`
	Spec struct {
		Schedule string `yaml:"schedule"`
		TimeZone string `yaml:"timeZone"`
	} `yaml:"spec"`
}

func (w workload) run(from time.Time, next int) (ScheduledRun, bool, error) {
	a := w.Metadata.Annotations
	if _, ours := a[AnnotationRegistries]; !ours {
		return ScheduledRun{}, false, nil
	}
	spec := w.Spec.Schedule
	if w.Kind == "Deployment" {
		spec = a[AnnotationSchedule]
	} else if w.Kind != "CronJob" {
		return ScheduledRun{}, false, nil
	}
	expr := spec
	if w.Spec.TimeZone != "" {
		expr = "CRON_TZ=" + w.Spec.TimeZone + " " + spec
	}
	s, err := schedule.Parse(expr)
	if err != nil {
		return ScheduledRun{}, false, fmt.Errorf("%s %s: schedule %q: %w", w.Kind, w.Metadata.Name, spec, err)
	}
	r := ScheduledRun{
		Kind: w.Kind, Name: w.Metadata.Name, Schedule: spec, TimeZone: w.Spec.TimeZone,
		Registries: split(a[AnnotationRegistries]), Clusters: split(a[AnnotationClusters]),
	}
	for t := from; len(r.Next) < next; {
		t = s.Next(t)
		r.Next = append(r.Next, t)
	}
	return r, true, nil
}

func split(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}

// sharedRegistries: one registry, one manager.
func sharedRegistries(runs []ScheduledRun) []string {
	owner := map[string]string{}
	var out []string
	for _, r := range runs {
		for _, reg := range r.Registries {
			if o, dup := owner[reg]; dup {
				out = append(out, fmt.Sprintf("registry %s is managed by both %s and %s", reg, o, r.Name))
				continue
			}
			owner[reg] = r.Name
		}
	}
	return out
}

// overlaps: runs over a shared cluster closer than overlapWindow during
// the week after from.
func overlaps(runs []ScheduledRun, from time.Time) []string {
	var out []string
	for i := range runs {
		for j := i + 1; j < len(runs); j++ {
			shared := sharedClusters(runs[i].Clusters, runs[j].Clusters)
			if len(shared) == 0 {
				continue
			}
			if at, ok := firstClash(runs[i], runs[j], from); ok {
				out = append(out, fmt.Sprintf("%s and %s both read cluster %s around %s (within %s): spread their schedules",
					runs[i].Name, runs[j].Name, strings.Join(shared, ","), at.Format(time.RFC3339), overlapWindow))
			}
		}
	}
	return out
}

func sharedClusters(a, b []string) []string {
	var out []string
	for _, c := range a {
		if slices.Contains(b, c) {
			out = append(out, c)
		}
	}
	return out
}

func firstClash(a, b ScheduledRun, from time.Time) (time.Time, bool) {
	sa, errA := parseRun(a)
	sb, errB := parseRun(b)
	if errA != nil || errB != nil {
		return time.Time{}, false
	}
	end := from.Add(7 * 24 * time.Hour)
	for ta := sa.Next(from); ta.Before(end); ta = sa.Next(ta) {
		tb := sb.Next(ta.Add(-overlapWindow))
		if tb.Sub(ta).Abs() < overlapWindow {
			return ta, true
		}
	}
	return time.Time{}, false
}

func parseRun(r ScheduledRun) (*schedule.Schedule, error) {
	if r.TimeZone != "" {
		return schedule.Parse("CRON_TZ=" + r.TimeZone + " " + r.Schedule)
	}
	return schedule.Parse(r.Schedule)
}

// RenderSchedules writes the report as a table.
func RenderSchedules(w io.Writer, rep ScheduleReport) error {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%-36s %-16s %-26s %s\n", "WORKLOAD", "SCHEDULE", "NEXT", "REGISTRIES / CLUSTERS")
	for _, r := range rep.Runs {
		next := "-"
		if len(r.Next) > 0 {
			next = r.Next[0].Format("2006-01-02 15:04 MST")
		}
		fmt.Fprintf(&b, "%-36s %-16s %-26s %s / %s\n", r.Kind+"/"+r.Name, r.Schedule, next,
			strings.Join(r.Registries, ","), strings.Join(r.Clusters, ","))
	}
	for _, e := range rep.Errors {
		fmt.Fprintf(&b, "error: %s\n", e)
	}
	for _, x := range rep.Warnings {
		fmt.Fprintf(&b, "warning: %s\n", x)
	}
	_, err := w.Write(b.Bytes())
	return err
}
