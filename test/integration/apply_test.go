//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/lock"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/test/integration/seed"
)

// applyEnv runs the CLI with the real clock (apply never takes a reference
// time), its own lock directory and the given environment.
type applyEnv struct {
	state string
	env   map[string]string
}

func newApplyEnv(t *testing.T) applyEnv {
	return applyEnv{state: t.TempDir(), env: map[string]string{}}
}

func (e applyEnv) run(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	b := cli.Binary{Name: "tidekeeper-oci", Providers: []string{"oci"}, Adapters: map[string]providers.Factory{"oci": oci.Factory}}
	lookup := func(k string) (string, bool) {
		if k == "XDG_STATE_HOME" {
			return e.state, true
		}
		if v, ok := e.env[k]; ok {
			return v, true
		}
		if k == "TIDEKEEPER_APPLY" {
			return "", false // never inherit the deployment key
		}
		return os.LookupEnv(k)
	}
	code := cli.RunWith(b, args, cli.Runtime{Stdout: &out, Stderr: &errb, LookupEnv: lookup, Clock: clock.Real{}})
	return out.String(), errb.String(), code
}

// applyConfig is writePlanConfig with the policy key (dryRun: false).
func applyConfig(t *testing.T, repo string, inUse core.Digest) string {
	cfg := writePlanConfig(t, repo, inUse)
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(b), "defaults:\n", "defaults:\n  dryRun: false\n", 1)
	if err := os.WriteFile(cfg, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func decodeReport(t *testing.T, out string) apply.Report {
	t.Helper()
	var r apply.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return r
}

// present reports which seeded digests are still in the registry.
func present(t *testing.T, repo string, d map[string]core.Digest) map[string]bool {
	t.Helper()
	ms, err := adapter(t).ListManifests(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	have := map[core.Digest]bool{}
	for _, m := range ms {
		have[m.Digest] = true
	}
	out := map[string]bool{}
	for name, dg := range d {
		out[name] = have[dg]
	}
	return out
}

var (
	deletedNames = []string{"old", "oldindex", "oldchild-a", "oldchild-b"}
	keptNames    = []string{"inuse", "release", "recent", "undated", "keptindex", "keptchild"}
)

// TestApplyNeedsBothKeysThenDeletes: without the deployment key nothing is
// deleted; with both keys exactly the planned digests go, the index before
// its children; a second run has nothing to do.
func TestApplyNeedsBothKeysThenDeletes(t *testing.T) {
	repo := repoName(t, "web")
	d := seedPlanRepo(t, repo)
	cfg := applyConfig(t, repo, d["inuse"])
	e := newApplyEnv(t)

	out, stderr, code := e.run(t, "apply", "--config", cfg)
	if r := decodeReport(t, out); code != cli.ExitOK || r.Registries[0].Status != apply.StatusNotAuthorized || !strings.Contains(r.Registries[0].Message, "--apply") {
		t.Fatalf("one key: exit %d %+v\n%s", code, r.Registries, stderr)
	}
	for _, n := range deletedNames {
		if !present(t, repo, d)[n] {
			t.Fatalf("%s deleted without the deployment key", n)
		}
	}

	out, stderr, code = e.run(t, "apply", "--config", cfg, "--apply")
	r := decodeReport(t, out)
	if code != cli.ExitOK || r.Registries[0].Status != apply.StatusApplied || r.Registries[0].Counts[apply.OutcomeDeleted] != 4 {
		t.Fatalf("both keys: exit %d %+v\n%s", code, r.Registries, stderr)
	}
	order := map[core.Digest]int{}
	for i, res := range r.Registries[0].Results {
		order[res.Digest] = i
	}
	if order[d["oldindex"]] > order[d["oldchild-a"]] || order[d["oldindex"]] > order[d["oldchild-b"]] {
		t.Fatalf("index must be deleted before its children: %+v", r.Registries[0].Results)
	}
	now := present(t, repo, d)
	for _, n := range deletedNames {
		if now[n] {
			t.Errorf("%s still present", n)
		}
	}
	for _, n := range keptNames {
		if !now[n] {
			t.Errorf("%s was deleted", n)
		}
	}

	out, _, code = e.run(t, "apply", "--config", cfg, "--apply")
	if r := decodeReport(t, out); code != cli.ExitOK || r.Registries[0].Status != apply.StatusNothingToDo {
		t.Fatalf("second run: exit %d %+v", code, r.Registries)
	}
}

// TestApplyReviewedPlan: only what the reviewed plan deleted and the fresh
// plan still deletes goes. A digest retagged as a release after the review
// and an old image pushed after it both survive; a modified plan file is
// rejected before anything is touched.
func TestApplyReviewedPlan(t *testing.T) {
	ctx := context.Background()
	repo := repoName(t, "web")
	d := seedPlanRepo(t, repo)
	cfg := applyConfig(t, repo, d["inuse"])
	e := newApplyEnv(t)
	planFile := filepath.Join(t.TempDir(), "plan.json")
	if _, stderr, code := e.run(t, "plan", "--config", cfg, "--output-file", planFile); code != cli.ExitOK {
		t.Fatalf("plan: %d\n%s", code, stderr)
	}

	// Tampered plan file: rejected, nothing deleted.
	raw, _ := os.ReadFile(planFile)
	tampered := filepath.Join(t.TempDir(), "tampered.json")
	_ = os.WriteFile(tampered, bytes.Replace(raw, []byte(`"decision":"keep"`), []byte(`"decision":"delete"`), 1), 0o600)
	if _, _, code := e.run(t, "apply", "--config", cfg, "--apply", "--plan-file", tampered); code != cli.ExitApply {
		t.Fatalf("tampered plan: exit %d", code)
	}
	if !present(t, repo, d)["old"] {
		t.Fatal("a rejected plan file must not delete anything")
	}

	// After the review: "old" becomes a release; a new old image appears.
	p := seed.Pusher{Endpoint: endpoint}
	if _, err := p.Image(ctx, repo, daysAgo(90), amd64, "old", "release-9"); err != nil {
		t.Fatal(err)
	}
	late, err := p.Image(ctx, repo, daysAgo(95), amd64, "late", "v0")
	if err != nil {
		t.Fatal(err)
	}
	d["late"] = core.Digest(late.Digest)

	out, stderr, code := e.run(t, "apply", "--config", cfg, "--apply", "--plan-file", planFile)
	r := decodeReport(t, out)
	if code != cli.ExitOK || r.ReviewedPlanHash == "" {
		t.Fatalf("exit %d %+v\n%s", code, r.Registries, stderr)
	}
	outcome := map[core.Digest]apply.Outcome{}
	for _, res := range r.Registries[0].Results {
		outcome[res.Digest] = res.Outcome
	}
	if outcome[d["old"]] != apply.OutcomeChanged || outcome[d["late"]] != apply.OutcomeNotReviewed || outcome[d["oldindex"]] != apply.OutcomeDeleted {
		t.Fatalf("%+v", r.Registries[0].Results)
	}
	now := present(t, repo, d)
	if !now["old"] || !now["late"] || now["oldindex"] || now["oldchild-a"] {
		t.Fatalf("after apply: %v", now)
	}
}

// TestApplySkipsLockedRegistry: another run holding the registry lock means
// nothing is touched and exit 90.
func TestApplySkipsLockedRegistry(t *testing.T) {
	repo := repoName(t, "web")
	d := seedPlanRepo(t, repo)
	cfg := applyConfig(t, repo, d["inuse"])
	e := newApplyEnv(t)
	_, release, err := lock.File{Dir: filepath.Join(e.state, "tidekeeper", "locks")}.Acquire(context.Background(), "oci", endpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	out, _, code := e.run(t, "apply", "--config", cfg, "--apply")
	if r := decodeReport(t, out); code != cli.ExitLocked || r.Registries[0].Status != apply.StatusLocked {
		t.Fatalf("exit %d %+v", code, r.Registries)
	}
	if !present(t, repo, d)["old"] {
		t.Fatal("a locked registry must not be touched")
	}
}
