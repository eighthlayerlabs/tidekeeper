// Package logging configures log/slog for tidekeeper: JSON lines by default
// (one object per event, Datadog-compatible attribute names) or human text,
// with central secret redaction. Logs go to stderr; results go to stdout.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
)

// Formats.
const (
	FormatJSON = "json"
	FormatText = "text"
)

// timestampLayout is RFC 3339 with milliseconds, as Datadog recommends.
const timestampLayout = "2006-01-02T15:04:05.000Z07:00"

// Options configure a logger. Service, Version and Env usually come from
// DD_SERVICE, DD_VERSION and DD_ENV (unified service tagging).
type Options struct {
	Format   string
	Level    string
	Name     string
	Service  string
	Version  string
	Env      string
	Redactor *Redactor
	// FixedTime replaces every record's time; tests use it for golden files.
	FixedTime *time.Time
	// Color colours the level of text logs (a terminal without NO_COLOR);
	// JSON is never coloured.
	Color bool
}

// New builds a logger writing to w.
func New(w io.Writer, o Options) (*slog.Logger, error) {
	level, err := parseLevel(o.Level)
	if err != nil {
		return nil, err
	}
	if o.Redactor == nil {
		o.Redactor = NewRedactor()
	}
	ho := &slog.HandlerOptions{Level: level, ReplaceAttr: replacer(o)}
	var h slog.Handler
	switch o.Format {
	case "", FormatJSON:
		h = slog.NewJSONHandler(w, ho)
	case FormatText:
		if o.Color {
			w = colorLevels{w}
		}
		h = slog.NewTextHandler(w, ho)
	default:
		return nil, fmt.Errorf("unknown log format %q (json, text)", o.Format)
	}
	return slog.New(h).With(baseAttrs(o)...), nil
}

func parseLevel(s string) (slog.Level, error) {
	switch strings.ToLower(s) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return slog.LevelInfo, fmt.Errorf("unknown log level %q (debug, info, warn, error)", s)
}

func baseAttrs(o Options) []any {
	name := o.Name
	if name == "" {
		name = "tidekeeper"
	}
	attrs := []any{slog.String("logger.name", name)}
	// A slice, not a map: attribute order must be stable across runs.
	for _, kv := range [][2]string{{"service", o.Service}, {"version", o.Version}, {"env", o.Env}} {
		if kv[1] != "" {
			attrs = append(attrs, slog.String(kv[0], kv[1]))
		}
	}
	return attrs
}

// replacer maps slog's built-in keys to Datadog names, redacts secrets and
// renames host keys: a top-level "host" overrides the Agent hostname in
// Datadog and drops the host's tags.
func replacer(o Options) func([]string, slog.Attr) slog.Attr {
	return func(groups []string, a slog.Attr) slog.Attr {
		if len(groups) == 0 {
			if a, ok := builtin(o, a); ok {
				return a
			}
		}
		return o.Redactor.Attr(a)
	}
}

// builtin handles the handler's own keys and reserved names.
func builtin(o Options, a slog.Attr) (slog.Attr, bool) {
	switch a.Key {
	case slog.TimeKey:
		t := a.Value.Time()
		if o.FixedTime != nil {
			t = *o.FixedTime
		}
		return slog.String("timestamp", t.UTC().Format(timestampLayout)), true
	case slog.MessageKey:
		return slog.String("message", o.Redactor.String(a.Value.String())), true
	case slog.LevelKey:
		return slog.String("level", strings.ToLower(a.Value.String())), true
	case "host", "hostname":
		return slog.Attr{Key: "target." + a.Key, Value: a.Value}, true
	}
	return a, false
}

// Err renders an error in Datadog's error.kind / error.message form.
func Err(err error) slog.Attr {
	if err == nil {
		return slog.Attr{}
	}
	return slog.Group("error", slog.String("kind", fmt.Sprintf("%T", err)), slog.String("message", err.Error()))
}
