package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
)

func samplePlan() plan.Plan {
	items := []decision.Item{
		{Digest: "sha256:0123456789abcdef0123", Tags: []string{"a|b"}, Decision: core.DecisionDelete, Reason: core.Reason{Kind: "rule", Ref: "old"}},
		{Digest: "sha256:2", Tags: []string{"x", "y"}, Decision: core.DecisionUntag, UntagTags: []string{"x"}, Reason: core.Reason{Kind: "rule", Ref: "dedupe"}},
		{Digest: "sha256:5", Decision: core.DecisionDelete, Reason: core.Reason{Kind: "rule", Ref: "dangling"}},
		{Digest: "sha256:3", Decision: core.DecisionKeep, Reason: core.Reason{Kind: "default", Ref: "default"}},
		{
			Digest: "sha256:4", Decision: core.DecisionBlockedInUse, Reason: core.Reason{Kind: "usage", Ref: "in-use"},
			Usage: []core.UsageRef{{Cluster: "c", Namespace: "n", Kind: "Deployment", Name: "w"}},
		},
	}
	return plan.Plan{
		PlanHash: "sha256:h", Provider: "oci", Disclaimer: plan.Disclaimer,
		Warnings: []plan.Warning{{Code: "w1", Message: "m"}},
		Registries: []plan.Registry{{
			Name: "r", Endpoint: "r.example.com", Status: "ok",
			Apply:        plan.Authorization{MissingKeys: []string{plan.KeyConfig}},
			Repositories: []plan.Repository{{RepoPlan: decision.RepoPlan{Name: "app", Items: items}}},
		}},
	}
}

func TestRenderFormats(t *testing.T) {
	p := samplePlan()
	var j bytes.Buffer
	if err := Render(&j, p, Options{}); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(j.Bytes()) || strings.Count(j.String(), "\n") != 1 {
		t.Fatal("default output must be one line of valid JSON")
	}
	var pretty bytes.Buffer
	_ = Render(&pretty, p, Options{Format: FormatJSON, Pretty: true})
	if !json.Valid(pretty.Bytes()) || strings.Count(pretty.String(), "\n") < 5 {
		t.Fatal("pretty JSON must be indented and valid")
	}
	var tbl bytes.Buffer
	_ = Render(&tbl, p, Options{Format: FormatTable})
	if strings.Contains(tbl.String(), "sha256:3") || !strings.Contains(tbl.String(), "(remove: x)") || !strings.Contains(tbl.String(), "c/n/deployment w") {
		t.Fatalf("table shows changes only:\n%s", tbl.String())
	}
	var verbose bytes.Buffer
	_ = Render(&verbose, p, Options{Format: FormatTable, Verbose: true})
	if !strings.Contains(verbose.String(), "sha256:3") {
		t.Fatal("verbose table lists every item")
	}
	var md bytes.Buffer
	_ = Render(&md, p, Options{Format: FormatMarkdown})
	if strings.Contains(md.String(), "<untagged>") || !strings.Contains(md.String(), `a\|b`) || !strings.Contains(md.String(), "missing key") || !strings.Contains(md.String(), "## Warnings") {
		t.Fatalf("markdown:\n%s", md.String())
	}
	if err := Render(&md, p, Options{Format: "xml"}); err == nil {
		t.Fatal("unknown format must fail")
	}
}
