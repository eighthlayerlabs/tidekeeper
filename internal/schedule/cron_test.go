package schedule

import (
	"strings"
	"testing"
	"time"
)

func mustParse(t *testing.T, spec string) *Schedule {
	t.Helper()
	s, err := Parse(spec)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func utc(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestNext(t *testing.T) {
	tests := []struct{ spec, after, want string }{
		{"*/15 * * * *", "2026-12-23 10:07", "2026-12-23 10:15"},
		{"*/15 * * * *", "2026-12-23 10:15", "2026-12-23 10:30"},
		{"0 3 * * *", "2026-12-23 10:00", "2026-12-24 03:00"},
		{"30 2 1 * *", "2026-12-23 00:00", "2027-01-01 02:30"},
		{"0 0 * * sun", "2026-12-23 00:00", "2026-12-27 00:00"},
		{"0 0 * * 7", "2026-12-23 00:00", "2026-12-27 00:00"},
		{"0 9 * * mon-fri", "2026-12-25 12:00", "2026-12-28 09:00"},
		{"0 0 13 * fri", "2026-12-23 00:00", "2026-12-25 00:00"}, // day 13 OR Friday
		{"0 0 29 feb *", "2026-03-01 00:00", "2028-02-29 00:00"},
		{"5-10/5 1,13 * jan,jul *", "2026-12-23 00:00", "2027-01-01 01:05"},
		{"10/20 * * * *", "2026-12-23 10:11", "2026-12-23 10:30"},
		{"@hourly", "2026-12-23 10:00", "2026-12-23 11:00"},
		{"@daily", "2026-12-23 10:00", "2026-12-24 00:00"},
		{"@weekly", "2026-12-23 10:00", "2026-12-27 00:00"},
		{"@monthly", "2026-12-23 10:00", "2027-01-01 00:00"},
		{"@yearly", "2026-12-23 10:00", "2027-01-01 00:00"},
	}
	for _, tt := range tests {
		got := mustParse(t, tt.spec).Next(utc(tt.after))
		if want := utc(tt.want); !got.Equal(want) {
			t.Errorf("%s after %s: got %s, want %s", tt.spec, tt.after, got, want)
		}
	}
}

func TestNextIsStrictlyAfterWithSeconds(t *testing.T) {
	s := mustParse(t, "* * * * *")
	at := utc("2026-12-23 10:00").Add(30 * time.Second)
	if got := s.Next(at); !got.Equal(utc("2026-12-23 10:01")) {
		t.Fatal(got)
	}
}

// TestDaylightSaving: Europe/Madrid goes 02:00 -> 03:00 on 2027-03-28 and
// 03:00 -> 02:00 on 2027-10-31.
func TestDaylightSaving(t *testing.T) {
	s := mustParse(t, "CRON_TZ=Europe/Madrid 30 2 * * *")
	madrid := s.Location()
	// Spring: 02:30 does not exist; it fires at the shifted instant, once.
	got := s.Next(time.Date(2027, 3, 28, 0, 0, 0, 0, madrid))
	if got.In(time.UTC) != time.Date(2027, 3, 28, 1, 30, 0, 0, time.UTC) {
		t.Fatalf("spring forward: %s", got.In(madrid))
	}
	// Autumn: 02:30 happens twice; it fires once that day.
	first := s.Next(time.Date(2027, 10, 31, 0, 0, 0, 0, madrid))
	second := s.Next(first)
	if first.In(madrid).Day() != 31 || second.In(madrid).Day() != 1 {
		t.Fatalf("fall back: %s then %s", first.In(madrid), second.In(madrid))
	}
	// Every 15 minutes through the repeated hour: never goes back in time.
	q := mustParse(t, "CRON_TZ=Europe/Madrid */15 * * * *")
	prev := time.Date(2027, 10, 31, 1, 0, 0, 0, madrid)
	for i := 0; i < 20; i++ {
		next := q.Next(prev)
		if !next.After(prev) {
			t.Fatalf("not monotonic: %s after %s", next, prev)
		}
		prev = next
	}
}

func TestParseErrors(t *testing.T) {
	for spec, want := range map[string]string{
		"":                               "want 5 fields",
		"* * * *":                        "want 5 fields",
		"60 * * * *":                     "out of range",
		"* 24 * * *":                     "out of range",
		"* * 0 * *":                      "out of range",
		"* * * 13 *":                     "out of range",
		"* * * * 8":                      "out of range",
		"5-1 * * * *":                    "backwards",
		"*/0 * * * *":                    "invalid step",
		"*/x * * * *":                    "invalid step",
		"0 0 30 feb *":                   "never fires",
		"@reboot":                        "unknown descriptor",
		"@every 5m":                      "unknown descriptor",
		"CRON_TZ=Mars/Olympus * * * * *": "unknown time zone",
		"CRON_TZ= * * * * *":             "unknown time zone",
		"* * * * funday":                 "out of range",
	} {
		if _, err := Parse(spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", spec, err, want)
		}
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"*/15 * * * *", "0 0 29 feb *", "CRON_TZ=Europe/Madrid 30 2 * * *", "@daily", "1-5/2,7 */3 1,15 jan-jun mon-fri"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, spec string) {
		s, err := Parse(spec)
		if err != nil {
			return
		}
		from := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
		next := s.Next(from)
		if next.IsZero() || !next.After(from) || next.Second() != 0 {
			t.Fatalf("%q: next %s after %s", spec, next, from)
		}
	})
}
