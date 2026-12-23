// Package schedule parses cron expressions and runs a job on them for
// `run --schedule` (ADR 0006, 0020, 0041). The parser is small and fuzzed:
// five fields, lists, ranges, steps, month and weekday names, the usual
// @descriptors and a CRON_TZ= prefix.
package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // CRON_TZ works in scratch and distroless images
)

// Schedule is a parsed cron expression.
type Schedule struct {
	spec                          string
	minute, hour, dom, month, dow uint64
	domRestricted, dowRestricted  bool
	loc                           *time.Location
}

type field struct {
	name     string
	min, max int
	names    map[string]int
}

var (
	months = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
	days   = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}
	fields = []field{
		{"minute", 0, 59, nil},
		{"hour", 0, 23, nil},
		{"day of month", 1, 31, nil},
		{"month", 1, 12, months},
		{"day of week", 0, 7, days}, // 7 is Sunday too
	}
	descriptors = map[string]string{
		"@yearly": "0 0 1 1 *", "@annually": "0 0 1 1 *", "@monthly": "0 0 1 * *",
		"@weekly": "0 0 * * 0", "@daily": "0 0 * * *", "@midnight": "0 0 * * *", "@hourly": "0 * * * *",
	}
)

// horizon bounds the search for the next run.
const horizon = 5

// Parse reads a cron expression, optionally prefixed with CRON_TZ=<zone>.
// Times are UTC unless a zone is given.
func Parse(spec string) (*Schedule, error) {
	loc, expr, err := splitZone(strings.TrimSpace(spec))
	if err != nil {
		return nil, fmt.Errorf("cron %q: %w", spec, err)
	}
	if expr, err = expandDescriptor(expr); err != nil {
		return nil, fmt.Errorf("cron %q: %w", spec, err)
	}
	parts := strings.Fields(expr)
	if len(parts) != len(fields) {
		return nil, fmt.Errorf("cron %q: want 5 fields (minute hour day-of-month month day-of-week), got %d", spec, len(parts))
	}
	bits := make([]uint64, len(fields))
	for i, p := range parts {
		if bits[i], err = parseField(p, fields[i]); err != nil {
			return nil, fmt.Errorf("cron %q: %s: %w", spec, fields[i].name, err)
		}
	}
	bits[4] |= bits[4] >> 7 & 1 // 7 is Sunday
	s := &Schedule{
		spec: spec, loc: loc, minute: bits[0], hour: bits[1], dom: bits[2], month: bits[3], dow: bits[4],
		domRestricted: !strings.HasPrefix(parts[2], "*"), dowRestricted: !strings.HasPrefix(parts[4], "*"),
	}
	if s.Next(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)).IsZero() {
		return nil, fmt.Errorf("cron %q: never fires (no such date)", spec)
	}
	return s, nil
}

// splitZone reads an optional CRON_TZ=<zone> prefix.
func splitZone(expr string) (*time.Location, string, error) {
	rest, ok := strings.CutPrefix(expr, "CRON_TZ=")
	if !ok {
		return time.UTC, expr, nil
	}
	zone, after, _ := strings.Cut(rest, " ")
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "" {
		return nil, "", fmt.Errorf("unknown time zone %q", zone)
	}
	return loc, strings.TrimSpace(after), nil
}

func expandDescriptor(expr string) (string, error) {
	if !strings.HasPrefix(expr, "@") {
		return expr, nil
	}
	if d, ok := descriptors[expr]; ok {
		return d, nil
	}
	return "", fmt.Errorf("unknown descriptor %s (use @yearly, @monthly, @weekly, @daily or @hourly)", expr)
}

// String returns the expression as given.
func (s *Schedule) String() string { return s.spec }

// Location is the time zone the expression is evaluated in.
func (s *Schedule) Location() *time.Location { return s.loc }

func parseField(p string, f field) (uint64, error) {
	var bits uint64
	for _, item := range strings.Split(p, ",") {
		b, err := parseItem(item, f)
		if err != nil {
			return 0, err
		}
		bits |= b
	}
	return bits, nil
}

// parseItem reads *, n, a-b, with an optional /step.
func parseItem(item string, f field) (uint64, error) {
	rng, stepStr, hasStep := strings.Cut(item, "/")
	step, err := parseStep(stepStr, hasStep, f)
	if err != nil {
		return 0, err
	}
	lo, hi, err := parseRange(rng, hasStep, f)
	if err != nil {
		return 0, err
	}
	var bits uint64
	for v := lo; v <= hi; v += step {
		bits |= 1 << uint(v)
	}
	return bits, nil
}

func parseStep(s string, has bool, f field) (int, error) {
	if !has {
		return 1, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > f.max {
		return 0, fmt.Errorf("invalid step %q", s)
	}
	return n, nil
}

// parseRange reads *, a-b or n; with a step, n means n to the end.
func parseRange(rng string, stepped bool, f field) (int, int, error) {
	if rng == "*" {
		return f.min, f.max, nil
	}
	if a, b, ok := strings.Cut(rng, "-"); ok {
		lo, err := value(a, f)
		if err != nil {
			return 0, 0, err
		}
		hi, err := value(b, f)
		if err != nil {
			return 0, 0, err
		}
		if lo > hi {
			return 0, 0, fmt.Errorf("range %q goes backwards", rng)
		}
		return lo, hi, nil
	}
	v, err := value(rng, f)
	if err != nil {
		return 0, 0, err
	}
	if stepped {
		return v, f.max, nil
	}
	return v, v, nil
}

func value(s string, f field) (int, error) {
	if v, ok := f.names[strings.ToLower(s)]; ok {
		return v, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < f.min || v > f.max {
		return 0, fmt.Errorf("value %q out of range %d-%d", s, f.min, f.max)
	}
	return v, nil
}

// Next returns the first run strictly after t, or the zero time if there is
// none within five years. Fields are matched on the wall clock of the
// schedule's zone, so a wall time repeated when clocks go back fires once,
// and one skipped when they go forward fires at the shifted instant.
func (s *Schedule) Next(t time.Time) time.Time {
	w := t.In(s.loc)
	// The wall clock as a calendar, in UTC (no DST), truncated to the minute.
	c := time.Date(w.Year(), w.Month(), w.Day(), w.Hour(), w.Minute(), 0, 0, time.UTC).Add(time.Minute)
	limit := c.Year() + horizon
	for c.Year() <= limit {
		next, ok := s.nextWall(c, limit)
		if !ok {
			return time.Time{}
		}
		at := time.Date(next.Year(), next.Month(), next.Day(), next.Hour(), next.Minute(), 0, 0, s.loc)
		if at.After(t) {
			return at
		}
		c = next.Add(time.Minute) // a repeated wall time already passed
	}
	return time.Time{}
}

// nextWall finds the first matching wall time at or after c (calendar in UTC).
func (s *Schedule) nextWall(c time.Time, limit int) (time.Time, bool) {
	for {
		if c.Year() > limit {
			return time.Time{}, false
		}
		switch {
		case s.month&(1<<uint(c.Month())) == 0:
			c = time.Date(c.Year(), c.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		case !s.dayMatches(c):
			c = time.Date(c.Year(), c.Month(), c.Day()+1, 0, 0, 0, 0, time.UTC)
		case s.hour&(1<<uint(c.Hour())) == 0:
			c = time.Date(c.Year(), c.Month(), c.Day(), c.Hour()+1, 0, 0, 0, time.UTC)
		case s.minute&(1<<uint(c.Minute())) == 0:
			c = c.Add(time.Minute)
		default:
			return c, true
		}
	}
}

// dayMatches applies cron's rule: when both day fields are restricted, a day
// matching either one runs.
func (s *Schedule) dayMatches(c time.Time) bool {
	dom := s.dom&(1<<uint(c.Day())) != 0
	dow := s.dow&(1<<uint(c.Weekday())) != 0
	if s.domRestricted && s.dowRestricted {
		return dom || dow
	}
	return dom && dow
}
