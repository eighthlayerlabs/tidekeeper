package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/explain"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

func TestRenderValidation(t *testing.T) {
	r := validate.Report{Config: "c.yaml", Status: validate.StatusFail, ExitCode: 30, Phases: []validate.Phase{
		{Number: 3, Name: "semantics", Status: validate.StatusFail, Checks: []validate.Check{
			{Status: validate.StatusOK, Code: "provider", Path: "provider", Message: "fine"},
			{Status: validate.StatusFail, Code: "rules", Path: "registries[0].rules", Message: "bad"},
			{Status: validate.StatusWarn, Code: "x", Message: "careful"},
		}},
	}}
	var j bytes.Buffer
	if err := RenderValidation(&j, r, Options{}); err != nil || !json.Valid(j.Bytes()) {
		t.Fatalf("json: %v", err)
	}
	var tbl bytes.Buffer
	_ = RenderValidation(&tbl, r, Options{Format: FormatTable})
	if got := squash(tbl.String()); strings.Contains(got, "fine") || !strings.Contains(got, "fail registries[0].rules bad") || !strings.Contains(got, "warn - careful") {
		t.Fatalf("table:\n%s", tbl.String())
	}
	var verbose bytes.Buffer
	_ = RenderValidation(&verbose, r, Options{Format: FormatTable, Verbose: true})
	if !strings.Contains(verbose.String(), "fine") {
		t.Fatal("verbose shows ok checks")
	}
}

func TestRenderExplain(t *testing.T) {
	e := explain.Explanation{Config: "c.yaml", Provider: "oci", Registries: []explain.Registry{{
		Name: "main", Endpoint: "r.example.com",
		Scopes:   []explain.Scope{{Scope: "registry", Effective: map[string]config.Value{"dryRun": {Value: true, Origin: "binary"}, "rules": {Value: []any{}, Origin: "registry"}}, Rules: []explain.RuleView{{ID: "old", Rule: "delete: olderThan=720h0m0s"}}}, {Scope: "repository:x", Error: "boom"}},
		Decision: &explain.Decision{Repository: "app", Steps: []string{"final decision: keep"}},
	}}}
	var tbl bytes.Buffer
	_ = RenderExplain(&tbl, e, Options{Format: FormatTable})
	for _, frag := range []string{"dryRun true (binary)", "rule old delete:", "error: boom", "final decision: keep"} {
		if !strings.Contains(squash(tbl.String()), frag) {
			t.Errorf("missing %q in:\n%s", frag, tbl.String())
		}
	}
	var j bytes.Buffer
	if err := RenderExplain(&j, e, Options{Pretty: true}); err != nil || !json.Valid(j.Bytes()) {
		t.Fatal("json explain")
	}
}

// squash collapses whitespace so assertions do not depend on tabwriter padding.
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }
