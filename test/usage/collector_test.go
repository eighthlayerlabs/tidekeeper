//go:build usage

package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/test/integration/seed"
)

// seedUsageRepos pushes the images the workloads of testdata/workloads.yaml
// reference, plus unused ones, all 90 days old. It returns digests by
// "repo:tag". Content is fixed, so re-seeding gives the same digests.
func seedUsageRepos(t *testing.T) map[string]core.Digest {
	t.Helper()
	ctx := context.Background()
	old := time.Now().UTC().Truncate(24 * time.Hour).Add(-90 * 24 * time.Hour)
	amd := seed.Platform{OS: "linux", Arch: "amd64"}
	out := map[string]core.Digest{}
	for _, img := range []struct{ repo, tag string }{
		{"web", "v1"},
		{"web", "v2"},
		{"web", "v0"},
		{"db", "migrate"},
		{"db", "v1"},
		{"db", "old"},
		{"agent", "v1"},
		{"job", "v1"},
		{"pod", "v1"},
		{"ghost", "other"},
	} {
		repo := "kindusage/" + img.repo
		desc, err := (seed.Pusher{Endpoint: registry}).Image(ctx, repo, old, amd, repo+":"+img.tag, img.tag)
		if err != nil {
			t.Fatalf("seed %s:%s (make registry-up?): %v", repo, img.tag, err)
		}
		out[img.repo+":"+img.tag] = core.Digest(desc.Digest)
	}
	return out
}

func usageConfig(t *testing.T) string {
	t.Helper()
	cfg := fmt.Sprintf(`version: 1
provider: oci
defaults:
  safeguards: {minKeep: 0, minAge: 1d, maxDeletePercent: 100}
clusters:
  - name: kind
    endpoint: %s
    caFile: %s
    auth: %s
registries:
  - name: local
    endpoint: %s
    authRef: {authType: anonymous, allowDiscouragedAuth: {reason: test registry}}
    transport: {plainHTTP: {reason: test registry without TLS}}
    discovery:
      repositories: [kindusage/web, kindusage/db, kindusage/agent, kindusage/job, kindusage/pod, kindusage/ghost]
    usageSources: [{kubernetes: {clusters: [kind]}}]
    rules: [{id: old, delete: {olderThanDays: 30}}]
`, server(t), kindFile(t, "ca.pem"), tokenAuth(t, "collector"), registry)
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestPlanProtectsEveryUsageKind: images referenced only by workloads that do
// not run (scaled to zero, suspended, unschedulable, failing to pull) are
// in use; unused images are deleted; a tag that cannot be resolved blocks
// its whole repository (ADR 0024).
func TestPlanProtectsEveryUsageKind(t *testing.T) {
	d := seedUsageRepos(t)
	out, stderr, code := run(t, "plan", "--config", usageConfig(t))
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}
	var p plan.Plan
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatal(err)
	}
	got := map[core.Digest]plan.Repository{}
	decisions := map[core.Digest]core.Decision{}
	kinds := map[core.Digest]string{}
	for _, repo := range p.Registries[0].Repositories {
		for _, it := range repo.Items {
			got[it.Digest] = repo
			decisions[it.Digest] = it.Decision
			if len(it.Usage) > 0 {
				kinds[it.Digest] = it.Usage[0].Kind + "/" + it.Usage[0].Name
			}
		}
	}
	want := map[string]struct {
		decision core.Decision
		by       string
	}{
		"web:v1":      {core.DecisionBlockedInUse, "Deployment/web"},
		"web:v2":      {core.DecisionBlockedInUse, "CronJob/nightly"},
		"web:v0":      {core.DecisionDelete, ""},
		"db:migrate":  {core.DecisionBlockedInUse, "StatefulSet/db"},
		"db:v1":       {core.DecisionBlockedInUse, "StatefulSet/db"},
		"db:old":      {core.DecisionDelete, ""},
		"agent:v1":    {core.DecisionBlockedInUse, "DaemonSet/agent"},
		"job:v1":      {core.DecisionBlockedInUse, "Job/once"},
		"pod:v1":      {core.DecisionBlockedInUse, "Pod/pulling"},
		"ghost:other": {core.DecisionUnknownUsage, ""},
	}
	for name, w := range want {
		dg := d[name]
		if decisions[dg] != w.decision || kinds[dg] != w.by {
			t.Errorf("%s: got %s by %q, want %s by %q", name, decisions[dg], kinds[dg], w.decision, w.by)
		}
	}
	if t.Failed() {
		t.Logf("plan:\n%s\nlogs:\n%s", out, stderr)
	}
}

func planDecisions(t *testing.T, cfg string) map[core.Digest]core.Decision {
	t.Helper()
	out, stderr, code := run(t, "plan", "--config", cfg)
	if code != 0 {
		t.Fatalf("plan exit %d\n%s", code, stderr)
	}
	var p plan.Plan
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatal(err)
	}
	got := map[core.Digest]core.Decision{}
	for _, repo := range p.Registries[0].Repositories {
		for _, it := range repo.Items {
			got[it.Digest] = it.Decision
		}
	}
	return got
}

// TestPushTopologyMatchesPull: `collect --publish` stores the cluster's
// usage in the registry; a plan whose only usage source is that snapshot
// (no cluster access at all) decides exactly like the plan that reads the
// cluster directly (ADR 0003, 0038).
func TestPushTopologyMatchesPull(t *testing.T) {
	seedUsageRepos(t)
	pull := usageConfig(t)
	const ref = registry + "/tidekeeper/usage:kind"
	if _, stderr, code := run(t, "collect", "--config", pull, "--cluster", "kind", "--publish", ref); code != 0 {
		t.Fatalf("collect exit %d\n%s", code, stderr)
	}
	consumer := fmt.Sprintf(`version: 1
provider: oci
defaults:
  safeguards: {minKeep: 0, minAge: 1d, maxDeletePercent: 100}
registries:
  - name: local
    endpoint: %s
    authRef: {authType: anonymous, allowDiscouragedAuth: {reason: test registry}}
    transport: {plainHTTP: {reason: test registry without TLS}}
    discovery:
      repositories: [kindusage/web, kindusage/db, kindusage/agent, kindusage/job, kindusage/pod, kindusage/ghost]
    usageSources: [{snapshot: {oci: "%s", maxAge: 10m}}]
    rules: [{id: old, delete: {olderThanDays: 30}}]
`, registry, ref)
	cfg := filepath.Join(t.TempDir(), "consumer.yaml")
	if err := os.WriteFile(cfg, []byte(consumer), 0o600); err != nil {
		t.Fatal(err)
	}
	fromPull, fromPush := planDecisions(t, pull), planDecisions(t, cfg)
	if len(fromPush) == 0 || fmt.Sprint(fromPull) != fmt.Sprint(fromPush) {
		t.Fatalf("pull %v\npush %v", fromPull, fromPush)
	}
	out, _, code := run(t, "preflight", "--config", cfg)
	if code != 0 {
		t.Fatalf("preflight of the consumer: exit %d\n%s", code, out)
	}
}
