package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
)

const (
	fixtures = "../../test/fixtures/plan/"
	golden   = "../../test/golden/"
)

// runPlanCmd runs `plan` against the plan fixtures with a fixed clock.
func runPlanCmd(t *testing.T, env map[string]string, extra ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	args := append([]string{
		"plan", "--config", fixtures + "config.yaml", "--inventory-file", fixtures + "inventory.json",
		"--usage-file", fixtures + "usage.json",
	}, extra...)
	rt := Runtime{
		Stdout: &out, Stderr: &errb, Clock: clock.Fixed(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)),
		LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok },
	}
	code := RunWith("tidekeeper-oci", args, rt)
	return out.String(), errb.String(), code
}

// assertGolden compares got with a golden file; UPDATE_GOLDEN=1 rewrites it.
func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	path := golden + name
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("%s differs from golden file (rerun with UPDATE_GOLDEN=1 after reviewing):\n%s", name, got)
	}
}

func TestPlanGoldenAndDeterministic(t *testing.T) {
	first, _, code := runPlanCmd(t, nil)
	if code != ExitPartial {
		t.Fatalf("exit = %d, want %d (mirror has no inventory)", code, ExitPartial)
	}
	second, _, _ := runPlanCmd(t, nil)
	if first != second {
		t.Fatal("two plans with the same input differ")
	}
	assertGolden(t, "plan.json", first)
	for _, f := range []struct{ format, file string }{{"table", "plan.table.txt"}, {"markdown", "plan.md"}} {
		out, _, _ := runPlanCmd(t, nil, "--output-format", f.format)
		assertGolden(t, f.file, out)
	}
}

func TestPlanDecisions(t *testing.T) {
	out, _, _ := runPlanCmd(t, nil)
	var p struct {
		Registries []struct {
			Name, Status string
			Apply        struct {
				Authorized  bool
				MissingKeys []string
			}
			Repositories []struct {
				Name  string
				Items []struct {
					Digest, Decision string
					UntagTags        []string
				}
			}
		}
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range p.Registries {
		for _, repo := range r.Repositories {
			for _, it := range repo.Items {
				got[it.Digest] = it.Decision + strings.Join(it.UntagTags, ",")
			}
		}
	}
	want := map[string]string{
		"sha256:a001": "delete", "sha256:a002": "keep", "sha256:a003": "keep", "sha256:a004": "delete",
		"sha256:a005": "protected", "sha256:a006": "blocked-in-use", "sha256:a007": "untagmain-41", "sha256:a008": "skipped-safeguard",
		"sha256:b001": "protected", "sha256:b002": "protected", "sha256:b003": "protected", "sha256:b004": "delete", "sha256:b005": "protected",
	}
	for d, w := range want {
		if got[d] != w {
			t.Errorf("%s: got %s want %s", d, got[d], w)
		}
	}
	if p.Registries[0].Apply.Authorized || len(p.Registries[0].Apply.MissingKeys) != 1 || p.Registries[1].Status != "failed" {
		t.Fatalf("registries: %+v", p.Registries)
	}
}

// Regression for rr/ bug 5: dry_run was validated but never used.
func TestPlanRegressionRR5DryRunIsHonoured(t *testing.T) {
	out, _, _ := runPlanCmd(t, map[string]string{"TIDEKEEPER_APPLY": "true"})
	if !strings.Contains(out, `"apply":{"authorized":true}`) {
		t.Fatalf("main: dryRun false + apply key must authorize:\n%s", out)
	}
	out, _, _ = runPlanCmd(t, map[string]string{"TIDEKEEPER_APPLY": "true"}, "--registry", "mirror")
	if strings.Contains(out, `"authorized":true`) {
		t.Fatal("mirror has no dryRun: false and must never be authorized")
	}
}

func TestPlanLogsAreJSONLines(t *testing.T) {
	_, logs, _ := runPlanCmd(t, map[string]string{"DD_SERVICE": "tidekeeper", "DD_ENV": "test"})
	ts := regexp.MustCompile(`"timestamp":"[^"]+"`)
	normalized := ts.ReplaceAllString(logs, `"timestamp":"<ts>"`)
	for _, line := range strings.Split(strings.TrimSpace(logs), "\n") {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %q", line)
		}
	}
	assertGolden(t, "plan.logs.json", normalized)
}

func TestPlanInputErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		code int
	}{
		{"missing flags", []string{"plan"}, ExitUsage},
		{"bad config", []string{"plan", "--config", fixtures + "inventory.json", "--inventory-file", fixtures + "inventory.json"}, ExitInput},
		{"bad inventory", []string{"plan", "--config", fixtures + "config.yaml", "--inventory-file", fixtures + "config.yaml"}, ExitInput},
		{"bad usage", []string{"plan", "--config", fixtures + "config.yaml", "--inventory-file", fixtures + "inventory.json", "--usage-file", fixtures + "config.yaml"}, ExitInput},
		{"bad reference time", []string{"plan", "--config", fixtures + "config.yaml", "--inventory-file", fixtures + "inventory.json", "--reference-time", "yesterday"}, ExitUsage},
		{"bad log format", []string{"plan", "--config", fixtures + "config.yaml", "--inventory-file", fixtures + "inventory.json", "--log-format", "xml"}, ExitUsage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			rt := Runtime{Stdout: &out, Stderr: &errb, Clock: clock.Fixed(time.Now()), LookupEnv: func(string) (string, bool) { return "", false }}
			if code := RunWith("x", tt.args, rt); code != tt.code {
				t.Fatalf("exit %d, want %d; stderr: %s", code, tt.code, errb.String())
			}
		})
	}
}

func TestPlanReferenceTimeFlagReproducesPlan(t *testing.T) {
	a, _, _ := runPlanCmd(t, nil, "--reference-time", "2026-12-17T12:00:00Z")
	b, _, _ := runPlanCmd(t, nil)
	if a != b {
		t.Fatal("--reference-time must reproduce the plan computed at that time")
	}
}
