//go:build usage

package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
	"github.com/eighthlayerlabs/tidekeeper/test/integration/seed"
)

// seedImages pushes 90-day-old images and returns digests by "repo:tag".
func seedImages(t *testing.T, imgs ...string) map[string]core.Digest {
	t.Helper()
	old := time.Now().UTC().Truncate(24 * time.Hour).Add(-90 * 24 * time.Hour)
	out := map[string]core.Digest{}
	for _, img := range imgs {
		repo, tag, _ := strings.Cut(img, ":")
		full := "kindusage/" + repo
		desc, err := (seed.Pusher{Endpoint: registry}).Image(context.Background(), full, old, seed.Platform{OS: "linux", Arch: "amd64"}, full+":"+tag, tag)
		if err != nil {
			t.Fatalf("seed %s: %v", img, err)
		}
		out[img] = core.Digest(desc.Digest)
	}
	return out
}

// extrasConfig writes a configuration for one repository; cluster is the
// YAML of the "kind" cluster entry (after "- name: kind"), sources the
// usageSources list.
func extrasConfig(t *testing.T, repo, cluster, sources string) string {
	t.Helper()
	cfg := fmt.Sprintf(`version: 1
provider: oci
defaults:
  safeguards: {minKeep: 0, minAge: 1d, maxDeletePercent: 100}
clusters:
  - name: kind
%s
registries:
  - name: local
    endpoint: %s
    authRef: {authType: anonymous, allowDiscouragedAuth: {reason: test registry}}
    transport: {plainHTTP: {reason: test registry without TLS}}
    discovery: {repositories: [kindusage/%s]}
    usageSources: %s
    rules: [{id: old, delete: {olderThanDays: 30}}]
`, cluster, registry, repo, sources)
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func kindCluster(t *testing.T, endpoint, sa, extra string) string {
	return fmt.Sprintf("    endpoint: %s\n    caFile: %s\n    auth: %s\n%s", endpoint, kindFile(t, "ca.pem"), tokenAuth(t, sa), extra)
}

// planRun runs plan and returns decisions and first-usage kinds by digest.
func planRun(t *testing.T, cfg string) (map[core.Digest]core.Decision, map[core.Digest]string, string) {
	t.Helper()
	out, stderr, code := run(t, "plan", "--config", cfg)
	if code != 0 {
		t.Fatalf("plan exit %d\n%s", code, stderr)
	}
	var p plan.Plan
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatal(err)
	}
	dec, by := map[core.Digest]core.Decision{}, map[core.Digest]string{}
	for _, repo := range p.Registries[0].Repositories {
		for _, it := range repo.Items {
			dec[it.Digest] = it.Decision
			if len(it.Usage) > 0 {
				by[it.Digest] = it.Usage[0].Kind + "/" + it.Usage[0].Name
			}
		}
	}
	return dec, by, out + stderr
}

// TestExtraWorkloadKinds: a custom resource (Widget) protects its image
// once declared in extraWorkloadKinds, and preflight reviews its access.
func TestExtraWorkloadKinds(t *testing.T) {
	d := seedImages(t, "crd:v1", "crd:old")
	cfg := extrasConfig(t, "crd", kindCluster(t, server(t), "collector", `    extraWorkloadKinds:
      - {group: test.tidekeeper.dev, version: v1, resource: widgets, kind: Widget, imagePaths: [spec.runner.image]}`),
		`[{kubernetes: {clusters: [kind]}}]`)
	dec, by, _ := planRun(t, cfg)
	if dec[d["crd:v1"]] != core.DecisionBlockedInUse || by[d["crd:v1"]] != "Widget/gadget" || dec[d["crd:old"]] != core.DecisionDelete {
		t.Fatalf("decisions %v usage %v", dec, by)
	}
	if out, _, code := run(t, "preflight", "--config", cfg); code != 0 {
		t.Fatalf("preflight exit %d\n%s", code, out)
	}
	// Without permission on the custom resource, preflight blocks.
	denied := extrasConfig(t, "crd", kindCluster(t, server(t), "no-permissions", `    extraWorkloadKinds:
      - {group: test.tidekeeper.dev, version: v1, resource: widgets, kind: Widget, imagePaths: [spec.runner.image]}`),
		`[{kubernetes: {clusters: [kind]}}]`)
	if out, _, code := run(t, "preflight", "--config", denied); code == 0 || !strings.Contains(out, "widgets.test.tidekeeper.dev") {
		t.Fatalf("preflight without access: exit %d\n%s", code, out)
	}
}

// TestHelmReleaseHistory: `collect --source helm`, run with its own
// namespaced identity, protects an image only the release history
// references (a `helm rollback` target), ADR 0007.
func TestHelmReleaseHistory(t *testing.T) {
	d := seedImages(t, "helm:v1", "helm:v2", "helm:old")
	collectCfg := extrasConfig(t, "helm", kindCluster(t, server(t), "helm-collector",
		`    helmReleases: {namespaces: [tidekeeper-helm], acknowledgeSecretAccess: {reason: kind test}}`),
		`[{kubernetes: {clusters: [kind]}}]`)
	const ref = registry + "/tidekeeper/usage:kind-helm"
	if _, stderr, code := run(t, "collect", "--config", collectCfg, "--cluster", "kind", "--source", "helm", "--publish", ref); code != 0 {
		t.Fatalf("collect --source helm exit %d\n%s", code, stderr)
	}
	// The helm identity cannot read workloads: the plain collection fails.
	if _, _, code := run(t, "collect", "--config", collectCfg, "--cluster", "kind"); code == 0 {
		t.Fatal("the helm collector identity must not list workloads cluster-wide")
	}
	cfg := extrasConfig(t, "helm", kindCluster(t, server(t), "collector", ""),
		fmt.Sprintf(`[{kubernetes: {clusters: [kind]}}, {snapshot: {oci: "%s", maxAge: 10m}}]`, ref))
	dec, by, _ := planRun(t, cfg)
	if dec[d["helm:v1"]] != core.DecisionBlockedInUse || !strings.HasPrefix(by[d["helm:v1"]], "HelmRelease/tidekeeper-test (revision 1)") ||
		dec[d["helm:v2"]] != core.DecisionBlockedInUse || dec[d["helm:old"]] != core.DecisionDelete {
		t.Fatalf("decisions %v usage %v", dec, by)
	}
	// Without the history only the live revision is protected.
	live, _, _ := planRun(t, extrasConfig(t, "helm", kindCluster(t, server(t), "collector", ""), `[{kubernetes: {clusters: [kind]}}]`))
	if live[d["helm:v1"]] != core.DecisionDelete {
		t.Fatalf("helm:v1 is referenced only by the history: %v", live)
	}
}

// TestLastSnapshotReuse: with lastSnapshot, a complete collection is kept;
// when the cluster is unreachable a fresh one is reused (warned) and a
// stale one is not (usage unknown, nothing deleted).
func TestLastSnapshotReuse(t *testing.T) {
	d := seedImages(t, "web:v1", "web:v0")
	last := filepath.Join(t.TempDir(), "last.json")
	reuse := fmt.Sprintf("    lastSnapshot: {file: %s}", last)
	sources := `[{kubernetes: {clusters: [kind]}}]`
	direct, _, _ := planRun(t, extrasConfig(t, "web", kindCluster(t, server(t), "collector", reuse), sources))
	if direct[d["web:v1"]] != core.DecisionBlockedInUse || direct[d["web:v0"]] != core.DecisionDelete {
		t.Fatalf("direct %v", direct)
	}
	if _, err := os.Stat(last); err != nil {
		t.Fatalf("last snapshot not stored: %v", err)
	}
	down := extrasConfig(t, "web", kindCluster(t, "https://tidekeeper-control-plane:1", "collector", reuse), sources)
	reused, _, logs := planRun(t, down)
	if fmt.Sprint(reused) != fmt.Sprint(direct) || !strings.Contains(logs, "reusing the last snapshot") {
		t.Fatalf("reused %v\n%s", reused, logs)
	}
	// Age the stored snapshot beyond the default maxAge (1h).
	data, err := os.ReadFile(last)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := usage.Decode(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	snap.CollectedAt = time.Now().Add(-2 * time.Hour)
	aged, _ := json.Marshal(snap)
	if err := os.WriteFile(last, aged, 0o600); err != nil {
		t.Fatal(err)
	}
	stale, _, _ := planRun(t, down)
	for img, dg := range d {
		if stale[dg] != core.DecisionUnknownUsage {
			t.Errorf("%s with a stale last snapshot: %s, want unknown usage", img, stale[dg])
		}
	}
}
