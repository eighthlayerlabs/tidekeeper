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

func TestRedactorPatterns(t *testing.T) {
	r := NewRedactor()
	for in, want := range map[string]string{
		"got Authorization: Basic dXNlcjpzM2NyM3QtdmFsdWU= back":  "got Authorization: Basic [REDACTED] back",
		"bearer abcdefgh.ijklmnop-qrst":                           "bearer [REDACTED]",
		"token eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJ4In0.c2lnbmF0dXJl": "token [REDACTED]",
		// A challenge is not a credential.
		`WWW-Authenticate: Bearer realm="https://auth.example.com/token"`: `WWW-Authenticate: Bearer realm="https://auth.example.com/token"`,
		`Basic realm="Registry Realm"`:                                    `Basic realm="Registry Realm"`,
	} {
		if got := r.String(in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestWriterRedactsAcrossWrites(t *testing.T) {
	r := NewRedactor()
	r.Add("s3cr3t-value")
	var out bytes.Buffer
	w := NewWriter(&out, r)
	for _, p := range []string{"first line s3c", "r3t-value end\nsecond ", "line s3cr3t-", "value"} {
		if _, err := w.Write([]byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(out.String(), "second") {
		t.Errorf("an incomplete line waits for its newline: %q", out.String())
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if want := "first line [REDACTED] end\nsecond line [REDACTED]"; out.String() != want {
		t.Errorf("got %q want %q", out.String(), want)
	}
}

func TestStructRedactsEveryString(t *testing.T) {
	type reason struct{ Message string }
	type kind string
	type report struct {
		Name    string
		Reason  *reason
		Notes   []string
		ByKey   map[string]kind
		Nested  map[string]reason
		private string
	}
	r := NewRedactor()
	r.Add(`pa"ss\word`)
	rep := report{
		Name: "x", Reason: &reason{Message: `denied: pa"ss\word`}, Notes: []string{`a pa"ss\word`},
		ByKey: map[string]kind{"k": `pa"ss\word`}, Nested: map[string]reason{"n": {Message: `pa"ss\word!`}},
		private: `pa"ss\word`,
	}
	r.Struct(&rep)
	if rep.Reason.Message != "denied: [REDACTED]" || rep.Notes[0] != "a [REDACTED]" || rep.ByKey["k"] != Redacted ||
		rep.Nested["n"].Message != "[REDACTED]!" || rep.Name != "x" {
		t.Errorf("%+v %+v", rep, *rep.Reason)
	}
}

func TestTextColors(t *testing.T) {
	var b bytes.Buffer
	log, err := New(&b, Options{Format: FormatText, Level: "debug", Color: true, FixedTime: &fixed})
	if err != nil {
		t.Fatal(err)
	}
	log.Error("e")
	log.Warn("w")
	log.Info("i")
	log.Debug("d")
	for _, want := range []string{"level=\x1b[31merror\x1b[0m ", "level=\x1b[33mwarn\x1b[0m ", "level=\x1b[36minfo\x1b[0m ", "level=\x1b[2mdebug\x1b[0m "} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q in\n%s", want, b.String())
		}
	}
	b.Reset()
	log, _ = New(&b, Options{Format: FormatJSON, Color: true, FixedTime: &fixed})
	log.Error("e")
	if strings.Contains(b.String(), "\x1b[") {
		t.Errorf("JSON is never coloured: %s", b.String())
	}
}
