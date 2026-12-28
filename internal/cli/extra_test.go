package cli

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
)

func TestExtraSubcommands(t *testing.T) {
	var got []string
	b := Binary{Name: "tk", Providers: []string{"oci"}, Extra: map[string]Extra{"init": {
		Summary: "assistant",
		Run: func(args []string, stdin io.Reader, stdout, _ io.Writer) int {
			in, _ := io.ReadAll(stdin)
			got = append(args, string(in))
			_, _ = io.WriteString(stdout, "ran")
			return 7
		},
	}}}
	var out bytes.Buffer
	rt := Runtime{Stdin: strings.NewReader("answers"), Stdout: &out, Stderr: &out}
	if code := RunWith(b, []string{"init", "-x"}, rt); code != 7 || strings.Join(got, ",") != "-x,answers" {
		t.Errorf("dispatch: %d %v", code, got)
	}
	out.Reset()
	RunWith(b, []string{"help"}, rt)
	if !strings.Contains(out.String(), "  init      assistant") {
		t.Errorf("usage lists the extra subcommand:\n%s", out.String())
	}
	out.Reset()
	if code := RunWith(Binary{Name: "tk"}, []string{"init"}, rt); code != ExitUsage {
		t.Errorf("binaries without it reject init: %d", code)
	}
}

// TestSecretsAreRedactedFromLogs: a secret value read through newResolver
// never appears in a log line, in attributes or in the message.
func TestSecretsAreRedactedFromLogs(t *testing.T) {
	var logs bytes.Buffer
	rt := Runtime{Stderr: &logs, LookupEnv: func(k string) (string, bool) { return "s3cr3t-value-123", k == "PW" }}
	log, err := newLogger(common{logFormat: "json", logLevel: "info"}, rt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newResolver(rt, "").Secret(config.SecretRef{Env: "PW"}); err != nil {
		t.Fatal(err)
	}
	log.Info("failed with s3cr3t-value-123", "error.message", "auth s3cr3t-value-123 rejected")
	if strings.Contains(logs.String(), "s3cr3t-value-123") || !strings.Contains(logs.String(), "[REDACTED]") {
		t.Errorf("secret in logs: %s", logs.String())
	}
}

// TestOneKubeClientPerCluster: preflight and collection share the run's
// cluster clients (a workload-identity token is fetched once per run).
func TestOneKubeClientPerCluster(t *testing.T) {
	u := &usageCollector{kube: map[string]*kubeClient{}, kubeEnv: kube.Env{
		LookupEnv: func(k string) (string, bool) { return "tok-123456", k == "TK_CLUSTER_TOKEN" },
	}}
	cl := config.Cluster{Name: "remote", Endpoint: "https://k8s.example.com", Auth: config.AuthRef{
		AuthType: "token", SecretRefs: map[string]config.SecretRef{"token": {Env: "TK_CLUSTER_TOKEN"}},
	}}
	u.kubeEnv.Secrets = auth.NewResolver(u.kubeEnv.LookupEnv, "")
	a, err := u.kubeClient(cl)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := u.kubeClient(cl); a != b {
		t.Error("a second use of the cluster builds another client")
	}
}

func TestWantsColor(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = r.Close(), w.Close() }()
	none := func(string) (string, bool) { return "", false }
	if wantsColor(&bytes.Buffer{}, none) || wantsColor(w, none) {
		t.Error("only a terminal is coloured, not a buffer or a pipe")
	}
	if wantsColor(os.Stderr, func(k string) (string, bool) { return "1", k == "NO_COLOR" }) {
		t.Error("NO_COLOR disables colours")
	}
}

func TestRunMetrics(t *testing.T) {
	m := newRunMetrics()
	started := time.Unix(1798120000, 0)
	report := apply.Report{
		Registries: []apply.RegistryReport{
			{Name: "main", Status: apply.StatusApplied, Counts: map[apply.Outcome]int{apply.OutcomeDeleted: 3, apply.OutcomeChanged: 1}},
			{Name: "mirror", Status: apply.StatusFailed},
		},
		Plan: plan.Plan{Registries: []plan.Registry{{Name: "main", Summary: decision.Summary{
			ByDecision: map[core.Decision]int{core.DecisionDelete: 4}, ReclaimBytes: 2048,
		}}}},
	}
	m.observe(started, started.Add(90*time.Second), ExitPartial, &report)
	m.observe(started, started.Add(time.Second), 30, nil)
	var b bytes.Buffer
	if _, err := m.r.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		`tidekeeper_runs_total{result="partial"} 1`, `tidekeeper_runs_total{result="invalid-config"} 1`,
		`tidekeeper_registry_runs_total{registry="main",status="applied"} 1`,
		`tidekeeper_registry_runs_total{registry="mirror",status="failed"} 1`,
		`tidekeeper_registry_actions_total{outcome="deleted",registry="main"} 3`,
		`tidekeeper_registry_last_success_timestamp_seconds{registry="main"} 1.79812009e+09`,
		`tidekeeper_registry_planned_actions{decision="delete",registry="main"} 4`,
		`tidekeeper_registry_reclaimable_bytes{registry="main"} 2048`,
		"tidekeeper_last_run_exit_code 30", `tidekeeper_build_info{go_version=`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, `last_success_timestamp_seconds{registry="mirror"}`) {
		t.Errorf("a failed registry has no success time:\n%s", out)
	}
}
