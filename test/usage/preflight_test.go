//go:build usage

// Cluster tests against the kind cluster "tidekeeper" (make kind-up; make
// test-usage prepares ServiceAccounts and tokens with hack/kind-fixtures.sh):
// preflight against kind and the local registry here, the usage collector
// in collector_test.go.
package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
	"github.com/eighthlayerlabs/tidekeeper/test/integration/seed"
)

// registry is the local registry:3, connected to the kind network by name.
const registry = "tidekeeper-registry:5000"

func kindFile(t *testing.T, name string) string {
	t.Helper()
	dir := os.Getenv("TK_KIND_DIR")
	if dir == "" {
		t.Fatal("TK_KIND_DIR is not set: run through 'make test-usage'")
	}
	p, err := filepath.Abs(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func server(t *testing.T) string {
	b, err := os.ReadFile(kindFile(t, "server"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

// config writes a configuration whose registry reads usage from one cluster
// authenticated as described by auth (a YAML flow mapping).
func config(t *testing.T, repo, auth, caFile string) string {
	t.Helper()
	ca := ""
	if caFile != "" {
		ca = "\n    caFile: " + caFile
	}
	cfg := fmt.Sprintf(`version: 1
provider: oci
clusters:
  - name: kind
    endpoint: %s
    auth: %s%s
registries:
  - name: local
    endpoint: %s
    authRef: {authType: anonymous, allowDiscouragedAuth: {reason: test registry}}
    transport: {plainHTTP: {reason: test registry without TLS}}
    discovery: {repositories: [%s]}
    usageSources: [{kubernetes: {clusters: [kind]}}]
    dryRun: false
    rules: [{delete: {olderThanDays: 30}}]
`, server(t), auth, ca, registry, repo)
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func run(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	b := cli.Binary{Name: "tidekeeper-oci", Providers: []string{"oci"}, Adapters: map[string]providers.Factory{"oci": oci.Factory}}
	rt := cli.Runtime{Stdout: &out, Stderr: &errb, LookupEnv: os.LookupEnv, Clock: clock.Real{}}
	code := cli.RunWith(b, args, rt)
	return out.String(), errb.String(), code
}

func phase6(t *testing.T, out string) validate.Phase {
	t.Helper()
	var rep validate.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("report: %v\n%s", err, out)
	}
	ph := rep.Phases[len(rep.Phases)-1]
	if ph.Number != 6 {
		t.Fatalf("phase 6 missing: %s", out)
	}
	return ph
}

func has(ph validate.Phase, status validate.Status, code string) bool {
	for _, c := range ph.Checks {
		if c.Status == status && c.Code == code && strings.HasPrefix(c.Path, "clusters[") {
			return true
		}
	}
	return false
}

func seedRepo(t *testing.T) string {
	t.Helper()
	repo := fmt.Sprintf("usage%d/web", time.Now().UnixNano())
	if _, err := (seed.Pusher{Endpoint: registry}).Image(context.Background(), repo, time.Now().Add(-48*time.Hour), seed.Platform{OS: "linux", Arch: "amd64"}, repo, "v1"); err != nil {
		t.Fatalf("seed %s (is the registry up? make registry-up): %v", registry, err)
	}
	return repo
}

func tokenAuth(t *testing.T, sa string) string {
	return fmt.Sprintf("{authType: token, secretRefs: {token: {file: %s}}}", kindFile(t, sa+".token"))
}

func TestPreflightCollectorIdentity(t *testing.T) {
	repo := seedRepo(t)
	out, stderr, code := run(t, "preflight", "--config", config(t, repo, tokenAuth(t, "collector"), kindFile(t, "ca.pem")))
	ph := phase6(t, out)
	if code != cli.ExitOK || !has(ph, validate.StatusOK, "access-review") || !has(ph, validate.StatusOK, "tls") {
		t.Fatalf("exit %d\n%s\n%s", code, out, stderr)
	}
	if has(ph, validate.StatusWarn, "least-privilege") {
		t.Fatal("the collector role must not read Secrets")
	}
}

func TestPreflightIdentityWithoutPermissionsBlocksApply(t *testing.T) {
	repo := seedRepo(t)
	cfg := config(t, repo, tokenAuth(t, "no-permissions"), kindFile(t, "ca.pem"))
	out, _, code := run(t, "preflight", "--config", cfg)
	if code != 60 || !has(phase6(t, out), validate.StatusFail, "access-review") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	out, _, _ = run(t, "plan", "--config", cfg, "--apply")
	var p plan.Plan
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatal(err)
	}
	if p.Registries[0].Apply.Authorized || !strings.Contains(strings.Join(p.Registries[0].Apply.BlockedBy, " "), "cluster kind failed preflight") {
		t.Fatalf("both keys present, but the cluster check must block apply: %+v", p.Registries[0].Apply)
	}
}

func TestPreflightKubeconfigAdmin(t *testing.T) {
	repo := seedRepo(t)
	auth := fmt.Sprintf("{authType: kubeconfig, secretRefs: {kubeconfig: {file: %s}}}", kindFile(t, "admin.kubeconfig"))
	out, stderr, code := run(t, "preflight", "--config", config(t, repo, auth, ""))
	ph := phase6(t, out)
	if code != cli.ExitOK || !has(ph, validate.StatusWarn, "least-privilege") {
		t.Fatalf("admin passes but is warned about Secrets access: exit %d\n%s\n%s", code, out, stderr)
	}
}

func TestPreflightRejectsWrongCA(t *testing.T) {
	repo := seedRepo(t)
	// The system roots do not trust the kind CA.
	out, _, code := run(t, "preflight", "--config", config(t, repo, tokenAuth(t, "collector"), ""))
	if code != 60 || !has(phase6(t, out), validate.StatusFail, "tls") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}
