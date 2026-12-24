package validate

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
)

const fixtures = "../../test/fixtures/config/"

// testEnv provides the variables the fixtures reference.
var testEnv = map[string]string{"TK_TEST_PASSWORD": "dummy-password", "TK_TEST_TOKEN": "dummy-token"}

func run(t *testing.T, path string, o Options) Result {
	t.Helper()
	o.Path = path
	if o.Providers == nil {
		o.Providers = []string{"oci"}
	}
	if o.LookupEnv == nil {
		o.LookupEnv = func(k string) (string, bool) { v, ok := testEnv[k]; return v, ok }
	}
	return Run(o)
}

func TestValidFixturesPass(t *testing.T) {
	files, _ := filepath.Glob(fixtures + "valid/*")
	if len(files) == 0 {
		t.Fatal("no valid fixtures")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			res := run(t, f, Options{})
			if res.Report.ExitCode != 0 || res.File == nil {
				t.Fatalf("exit %d: %+v", res.Report.ExitCode, failures(res.Report))
			}
		})
	}
}

// expectation is read from the "# expect-*" header of an invalid fixture.
type expectation struct {
	exit          int
	path, message string
	providers     []string // "# providers: acr" validates as that binary (default oci)
}

func readExpectation(t *testing.T, file string) expectation {
	t.Helper()
	fh, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fh.Close() }()
	var e expectation
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimPrefix(sc.Text(), "# "), ": ")
		if !ok {
			continue
		}
		switch k {
		case "expect-exit":
			e.exit, _ = strconv.Atoi(v)
		case "expect-path":
			e.path = strings.TrimPrefix(v, "-") // "-" means no path
		case "expect-message":
			e.message = v
		case "providers":
			e.providers = strings.Split(v, ",")
		}
	}
	if e.exit == 0 || e.message == "" {
		t.Fatalf("%s: missing expect-exit/expect-message header", file)
	}
	return e
}

func TestInvalidFixturesFailWithCodeAndMessage(t *testing.T) {
	files, _ := filepath.Glob(fixtures + "invalid/*")
	if len(files) < 30 {
		t.Fatalf("expected the full invalid fixture set, got %d", len(files))
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			want := readExpectation(t, f)
			res := run(t, f, Options{Providers: want.providers})
			if res.Report.ExitCode != want.exit {
				t.Fatalf("exit %d, want %d: %+v", res.Report.ExitCode, want.exit, failures(res.Report))
			}
			if !hasFailure(res.Report, want.path, want.message) {
				t.Fatalf("no failure at %q containing %q in %+v", want.path, want.message, failures(res.Report))
			}
		})
	}
}

func failures(r Report) []Check {
	var out []Check
	for _, p := range r.Phases {
		for _, c := range p.Checks {
			if c.Status == StatusFail {
				out = append(out, c)
			}
		}
	}
	return out
}

func hasFailure(r Report, path, msg string) bool {
	for _, c := range failures(r) {
		if c.Path == path && strings.Contains(c.Message, msg) {
			return true
		}
	}
	return false
}

func TestPhasesAfterFailureAreSkipped(t *testing.T) {
	res := run(t, fixtures+"invalid/p2-unknown-field.yaml", Options{})
	got := ""
	for _, p := range res.Report.Phases {
		got += string(p.Status)[:1]
	}
	if got != "ofsss" {
		t.Fatalf("phase statuses %q, want ok,fail,skipped x3", got)
	}
}

func TestAllInOneAcceptsEveryProvider(t *testing.T) {
	f := filepath.Join(t.TempDir(), "acr.yaml")
	cfg := "version: 1\nprovider: acr\nregistries:\n  - name: main\n    endpoint: myregistry.azurecr.io\n    authRef: {authType: workload-identity}\n    acknowledgeUnmonitoredClusters: {reason: test}\n"
	if err := os.WriteFile(f, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := run(t, f, Options{}); res.Report.ExitCode != 30 {
		t.Fatalf("tidekeeper-oci must reject acr: %d", res.Report.ExitCode)
	}
	if res := run(t, f, Options{Providers: spec.Names()}); res.Report.ExitCode != 0 {
		t.Fatalf("all-in-one must accept acr: %+v", failures(res.Report))
	}
}

func TestSecretFilePermissions(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "token")
	if err := os.WriteFile(secret, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := func(strict bool) string {
		s := "version: 1\nprovider: oci\n"
		if strict {
			s += "strictSecretFilePermissions: true\n"
		}
		return s + "registries:\n  - name: main\n    endpoint: r.example.com\n    authRef: {authType: static-token, secretRefs: {token: {file: token}}}\n    acknowledgeUnmonitoredClusters: {reason: test}\n"
	}
	path := filepath.Join(dir, "c.yaml")
	_ = os.WriteFile(path, []byte(cfg(false)), 0o600)
	if res := run(t, path, Options{}); res.Report.ExitCode != 0 || res.Report.Status != StatusWarn {
		t.Fatalf("0644 must warn: %+v", res.Report)
	}
	_ = os.WriteFile(path, []byte(cfg(true)), 0o600)
	if res := run(t, path, Options{}); res.Report.ExitCode != 40 {
		t.Fatalf("strict must fail: %+v", failures(res.Report))
	}
	_ = os.Chmod(secret, 0o600)
	if res := run(t, path, Options{}); res.Report.ExitCode != 0 {
		t.Fatalf("0600 must pass strict: %+v", failures(res.Report))
	}
}

func TestCoherence(t *testing.T) {
	res := run(t, fixtures+"valid/minimal.yaml", Options{Apply: true})
	if res.Report.Status != StatusWarn {
		t.Fatalf("--apply with every registry in dryRun must warn: %+v", res.Report.Phases[4])
	}
	res = run(t, fixtures+"valid/minimal.yaml", Options{OutputFiles: []string{"/nonexistent-dir/plan.json"}})
	if res.Report.ExitCode != 50 {
		t.Fatalf("unwritable output must fail phase 5: %d", res.Report.ExitCode)
	}
	res = run(t, fixtures+"valid/minimal.yaml", Options{OutputFiles: []string{filepath.Join(t.TempDir(), "plan.json")}})
	if res.Report.ExitCode != 0 {
		t.Fatalf("writable output: %+v", failures(res.Report))
	}
}

func TestStaticRuleWarnings(t *testing.T) {
	f := filepath.Join(t.TempDir(), "w.yaml")
	cfg := "version: 1\nprovider: oci\nregistries:\n  - name: main\n    endpoint: r.example.com\n    authRef: {authType: static-token, secretRefs: {token: {env: TK_TEST_TOKEN}}}\n    acknowledgeUnmonitoredClusters: {reason: static rules test}\n    allowDeleteAllByTags: true\n" +
		"    rules:\n      - {id: k, keep: {tagPrefix: rel}}\n      - {id: dead, delete: {tagPrefix: release-}}\n      - {id: overlap, delete: {tagPrefix: r, olderThanDays: 1}}\n      - {id: exact, delete: {tags: [rel-1, rel-2]}}\n"
	_ = os.WriteFile(f, []byte(cfg), 0o600)
	res := run(t, f, Options{})
	var msgs []string
	for _, c := range res.Report.Phases[2].Checks {
		if c.Status == StatusWarn {
			msgs = append(msgs, c.Message)
		}
	}
	all := strings.Join(msgs, "\n")
	for _, frag := range []string{"rule dead can never delete", "rule exact can never delete", "rules overlap and k overlap"} {
		if !strings.Contains(all, frag) {
			t.Errorf("missing warning %q in:\n%s", frag, all)
		}
	}
}

func TestRegistryFilterLimitsCredentialChecks(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "two.yaml")
	cfg := "version: 1\nprovider: oci\nregistries:\n" +
		"  - {name: a, endpoint: a.example.com, authRef: {authType: static-token, secretRefs: {token: {env: TK_TEST_TOKEN}}}, acknowledgeUnmonitoredClusters: {reason: test}}\n" +
		"  - {name: b, endpoint: b.example.com, authRef: {authType: static-token, secretRefs: {token: {env: TK_TEST_UNSET}}}, acknowledgeUnmonitoredClusters: {reason: test}}\n"
	_ = os.WriteFile(f, []byte(cfg), 0o600)
	if res := run(t, f, Options{}); res.Report.ExitCode != 40 {
		t.Fatalf("whole file: b's missing secret must fail: %d", res.Report.ExitCode)
	}
	if res := run(t, f, Options{Registry: "a"}); res.Report.ExitCode != 0 {
		t.Fatalf("--registry a must ignore b's environment: %+v", failures(res.Report))
	}
	if res := run(t, f, Options{Registry: "ghost"}); res.Report.ExitCode != 30 {
		t.Fatalf("unknown --registry must fail phase 3: %d", res.Report.ExitCode)
	}
}

// TestScheduleIsRejectedInCronJobs: a CronJob's schedule lives in the chart;
// one in the file too would be a second source of truth (ADR 0006).
func TestScheduleIsRejectedInCronJobs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "c.yaml")
	cfg := "version: 1\nprovider: oci\nschedule: \"*/15 * * * *\"\nregistries:\n  - name: main\n    endpoint: registry.example.com\n    authRef: {authType: basic, params: {username: ci}, secretRefs: {password: {env: TK_TEST_PASSWORD}}}\n    acknowledgeUnmonitoredClusters: {reason: test}\n"
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(kind string) func(string) (string, bool) {
		return func(k string) (string, bool) {
			if k == EnvWorkload && kind != "" {
				return kind, true
			}
			v, ok := testEnv[k]
			return v, ok
		}
	}
	if res := run(t, path, Options{LookupEnv: env("")}); res.Report.Failed() {
		t.Fatalf("schedule outside a CronJob is fine: %+v", res.Report)
	}
	if res := run(t, path, Options{LookupEnv: env("cronjob")}); !res.Report.Failed() || res.Report.ExitCode != 50 {
		t.Fatalf("schedule in a CronJob must fail phase 5: %+v", res.Report)
	}
}

// TestClustersFromCredentials: clusters loaded from clustersFrom get the
// same phase-4 credential checks as inline ones.
func TestClustersFromCredentials(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("clusters.yaml", "- name: remote\n  endpoint: https://k8s.example.com\n  auth: {authType: token, secretRefs: {token: {env: TK_MISSING_CLUSTER_TOKEN}}}\n")
	cfg := write("config.yaml", `version: 1
provider: oci
clustersFrom: clusters.yaml
registries:
  - name: main
    endpoint: registry.example.com
    authRef: {authType: basic, params: {username: ci}, secretRefs: {password: {env: TK_TEST_PASSWORD}}}
    usageSources: [{kubernetes: {clusters: [remote]}}]
    rules: [{id: old, delete: {olderThanDays: 30}}]
`)
	res := run(t, cfg, Options{})
	if res.Report.ExitCode != 40 {
		t.Fatalf("want phase 4 to fail on the missing cluster token, got exit %d: %+v", res.Report.ExitCode, failures(res.Report))
	}
	found := false
	for _, c := range failures(res.Report) {
		found = found || strings.HasPrefix(c.Path, "clustersFrom(clusters.yaml)[0].auth")
	}
	if !found {
		t.Errorf("the failure names the clustersFrom cluster: %+v", failures(res.Report))
	}
}

// TestOrphanReferrersNotDeadNextToKeepAll: keep rules never see the
// referrers orphanReferrers selects, so no "can never delete" warning.
func TestOrphanReferrersNotDeadNextToKeepAll(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(cfg, []byte(`version: 1
provider: oci
registries:
  - name: main
    endpoint: registry.example.com
    authRef: {authType: basic, params: {username: ci}, secretRefs: {password: {env: TK_TEST_PASSWORD}}}
    acknowledgeUnmonitoredClusters: {reason: test fixture}
    rules:
      - {id: all, keep: {all: true}}
      - {id: orphans, delete: {orphanReferrers: true}}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ph := range run(t, cfg, Options{}).Report.Phases {
		for _, c := range ph.Checks {
			if c.Code == "rule-dead" && strings.Contains(c.Message, "orphans") {
				t.Errorf("false dead-rule warning: %s", c.Message)
			}
		}
	}
}
