package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

var fixed = time.Date(2026, 12, 17, 10, 20, 30, 123_456_789, time.UTC)

func newTest(t *testing.T, o Options) (*slog.Logger, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	o.FixedTime = &fixed
	l, err := New(&buf, o)
	if err != nil {
		t.Fatal(err)
	}
	return l, &buf
}

func TestJSONHasDatadogAttributes(t *testing.T) {
	l, buf := newTest(t, Options{Service: "tidekeeper", Version: "v1.0.0", Env: "prod"})
	l.Error("delete failed", "registry", "main", "host", "r.example.com", Err(errors.New("boom")))
	var m map[string]any
	if err := json.Unmarshal(buf.Bytes(), &m); err != nil {
		t.Fatalf("not one JSON object per line: %v\n%s", err, buf)
	}
	want := map[string]any{
		"timestamp": "2026-12-17T10:20:30.123Z", "level": "error", "message": "delete failed",
		"logger.name": "tidekeeper", "service": "tidekeeper", "version": "v1.0.0", "env": "prod",
		"registry": "main", "target.host": "r.example.com",
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %v, want %v", k, m[k], v)
		}
	}
	if _, ok := m["host"]; ok {
		t.Error("top-level host must be renamed")
	}
	e, _ := m["error"].(map[string]any)
	if e["message"] != "boom" || e["kind"] != "*errors.errorString" {
		t.Errorf("error group: %v", m["error"])
	}
	if strings.Count(buf.String(), "\n") != 1 {
		t.Error("exactly one line per event")
	}
}

func TestRedaction(t *testing.T) {
	r := NewRedactor()
	r.Add("s3cr3t-value", "abc")
	l, buf := newTest(t, Options{Redactor: r})
	l.Info("auth", "password", "hunter22", "url", "https://u:s3cr3t-value@r.example.com", "Authorization", "Bearer x", "short", "abc",
		slog.Group("auth", "clientSecret", "zzz"))
	out := buf.String()
	for _, leak := range []string{"hunter22", "s3cr3t-value", "Bearer x", "zzz"} {
		if strings.Contains(out, leak) {
			t.Errorf("leaked %q: %s", leak, out)
		}
	}
	if !strings.Contains(out, `"short":"abc"`) {
		t.Error("short values must not be registered as secrets")
	}
}

func TestTextFormatAndLevels(t *testing.T) {
	l, buf := newTest(t, Options{Format: FormatText, Level: "warn"})
	l.Info("hidden")
	l.Warn("shown", "repository", "app")
	out := buf.String()
	if strings.Contains(out, "hidden") || !strings.Contains(out, "level=warn") || !strings.Contains(out, "message=shown") {
		t.Fatalf("got %q", out)
	}
}

func TestOptionErrors(t *testing.T) {
	if _, err := New(&bytes.Buffer{}, Options{Format: "xml"}); err == nil {
		t.Error("unknown format must fail")
	}
	if _, err := New(&bytes.Buffer{}, Options{Level: "loud"}); err == nil {
		t.Error("unknown level must fail")
	}
	for _, lv := range []string{"debug", "info", "warning", "error", ""} {
		if _, err := parseLevel(lv); err != nil {
			t.Errorf("%s: %v", lv, err)
		}
	}
	if Err(nil).Key != "" {
		t.Error("Err(nil) must be empty")
	}
}

// TestGoldenLogs pins the exact JSON and text renderings (spec 7, golden files).
func TestGoldenLogs(t *testing.T) {
	for _, format := range []string{FormatJSON, FormatText} {
		t.Run(format, func(t *testing.T) {
			l, buf := newTest(t, Options{Format: format, Service: "tidekeeper", Version: "v0.0.0-test", Env: "test"})
			l.Info("registry planned", "provider", "oci", "registry", "main", "decision", "delete", "count", 3)
			l.Warn("image in use", "repository", "apps/web", "digest", "sha256:a006", "cluster", "prod-eu", "workload", "web")
			l.Error("listing failed", "registry", "mirror", Err(errors.New("connection refused")))
			path := "../../test/golden/logs." + format + ".golden"
			if os.Getenv("UPDATE_GOLDEN") == "1" {
				if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if buf.String() != string(want) {
				t.Fatalf("differs from %s:\n%s", path, buf.String())
			}
		})
	}
}
