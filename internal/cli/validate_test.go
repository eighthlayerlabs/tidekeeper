package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

const configFixtures = "../../test/fixtures/config/"

func TestValidateCommand(t *testing.T) {
	env := map[string]string{"TK_TEST_PASSWORD": "x-dummy", "TK_TEST_TOKEN": "x-dummy"}
	out, _, code := runCmd(t, env, "validate", "--config", configFixtures+"valid/rich.yaml")
	var rep struct {
		Status string
		Phases []struct{ Status string }
	}
	if code != 0 || json.Unmarshal([]byte(out), &rep) != nil || len(rep.Phases) != 5 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	out, _, code = runCmd(t, env, "validate", "--config", configFixtures+"invalid/p3-bad-regex.yaml", "--output-format", "table")
	if code != 30 || !strings.Contains(out, "registries[0].rules[0].keep.tagRegex") || !strings.Contains(out, "phase 4 credentials  skipped") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if _, _, code := runCmd(t, nil, "validate"); code != ExitUsage {
		t.Fatalf("missing --config: %d", code)
	}
}

func TestExplainCommand(t *testing.T) {
	out, _, code := runCmd(t, nil, "explain", "--config", fixtures+"config.yaml", "--registry", "main", "--output-format", "table")
	for _, frag := range []string{"scope registry", "scope repository:apps/*", "protectedTags", "(repository:apps/*)", "rule old", "delete: olderThan=720h0m0s by created", "safeguards.minKeep"} {
		if !strings.Contains(out, frag) {
			t.Errorf("missing %q (exit %d):\n%s", frag, code, out)
		}
	}
	out, _, code = runCmd(t, nil, "explain", "--config", fixtures+"config.yaml", "--registry", "main", "--inventory-file", fixtures+"inventory.json",
		"--digest", "sha256:a003", "--reference-time", "2026-12-17T12:00:00Z", "--output-format", "table")
	for _, frag := range []string{"decision for sha256:a003 in apps/web", "rule votes: old=delete, versions=keep", "merge: a keep vote wins (rule versions)", "final decision: keep"} {
		if !strings.Contains(out, frag) {
			t.Errorf("missing %q (exit %d):\n%s", frag, code, out)
		}
	}
	if _, _, code := runCmd(t, nil, "explain", "--config", fixtures+"config.yaml", "--digest", "sha256:a003"); code != ExitUsage {
		t.Fatalf("--digest without inventory: %d", code)
	}
	if _, _, code := runCmd(t, nil, "explain", "--config", fixtures+"config.yaml", "--inventory-file", fixtures+"inventory.json", "--digest", "sha256:nope"); code != ExitInput {
		t.Fatalf("unknown digest: %d", code)
	}
	if out, _, code := runCmd(t, nil, "explain", "--config", configFixtures+"invalid/p1-duplicate-key.yaml"); code != 10 || !strings.Contains(out, "duplicate key") {
		t.Fatalf("explain must validate first: %d %s", code, out)
	}
}
