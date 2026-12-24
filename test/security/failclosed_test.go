//go:build security

package security

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
)

const fixtures = "../fixtures/plan/"

// TestUsageUnknownDeletesNothing: when usage cannot be established, the
// registry's images are not deleted, whatever the rules say. Every way a
// usage source can be unusable is tried: a missing snapshot, a stale one,
// one dated in the future, and a cluster that does not answer.
func TestUsageUnknownDeletesNothing(t *testing.T) {
	cfg, err := os.ReadFile(fixtures + "config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := filepath.Abs(fixtures + "inventory.json")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := func(collected time.Time) string {
		return `{"version":1,"source":"prod-eu","collectedAt":"` + collected.Format(time.RFC3339) + `","complete":true,"references":[]}`
	}
	cluster := `clusters:
  - name: prod-eu
    endpoint: https://127.0.0.1:1
    auth: {authType: token, secretRefs: {token: {env: TK_CLUSTER_TOKEN}}}
`
	for name, setup := range map[string]func(dir string) string{
		"missing snapshot": func(string) string { return string(cfg) },
		"stale snapshot": func(dir string) string {
			write(t, dir, "usage.json", snapshot(refTime.Add(-60*24*time.Hour)))
			return string(cfg)
		},
		"snapshot from the future": func(dir string) string {
			write(t, dir, "usage.json", snapshot(refTime.Add(48*time.Hour)))
			return string(cfg)
		},
		"cluster that does not answer": func(string) string {
			s := strings.Replace(string(cfg), "registries:\n", cluster+"registries:\n", 1)
			return strings.Replace(s, "- snapshot: {file: usage.json, maxAge: 30d}", "- kubernetes: {clusters: [prod-eu]}", 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := write(t, dir, "config.yaml", setup(dir))
			env := map[string]string{"REGISTRY_PASSWORD": "x-password", "MIRROR_TOKEN": "x-token", "TK_CLUSTER_TOKEN": "x-cluster-token"}
			out, stderr, code := run(t, env, "plan", "--config", path, "--registry", "main",
				"--inventory-file", inventory, "--reference-time", refTime.Format(time.RFC3339))
			var p plan.Plan
			if err := json.Unmarshal([]byte(out), &p); err != nil {
				t.Fatalf("exit %d: %v\n%s\n%s", code, err, out, stderr)
			}
			unknown := 0
			for _, repo := range p.Registries[0].Repositories {
				for _, it := range repo.Items {
					if it.Decision.Removes() {
						t.Errorf("%s %s: %s with usage unknown", repo.Name, it.Digest, it.Decision)
					}
					if it.Decision == core.DecisionUnknownUsage {
						unknown++
					}
				}
			}
			if unknown == 0 {
				t.Errorf("the rules would delete images here: some must be unknown-usage\n%s", out)
			}
		})
	}

	// Control: with the fixture's valid snapshot the same rules delete
	// images, so the cases above are not vacuous.
	dir := t.TempDir()
	usage, err := os.ReadFile(fixtures + "usage.json")
	if err != nil {
		t.Fatal(err)
	}
	write(t, dir, "usage.json", string(usage))
	path := write(t, dir, "config.yaml", string(cfg))
	out, _, _ := run(t, map[string]string{"REGISTRY_PASSWORD": "x-password", "MIRROR_TOKEN": "x-token"}, "plan", "--config", path,
		"--registry", "main", "--inventory-file", inventory, "--reference-time", refTime.Format(time.RFC3339))
	var p plan.Plan
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatal(err)
	}
	if p.Registries[0].Summary.ByDecision[core.DecisionDelete] == 0 {
		t.Errorf("control: with usage known the rules delete something\n%s", out)
	}
}
