package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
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

func TestTableAbbreviatesDigestsInReasons(t *testing.T) {
	full := "sha256:" + strings.Repeat("ab", 32)
	got := reasonText(decision.Item{Reason: core.Reason{Kind: "protection", Ref: "index", Message: "child of kept index " + full}})
	if strings.Contains(got, full) || !strings.Contains(got, "child of kept index sha256:abababababab") {
		t.Fatal(got)
	}
}

func TestApplySummary(t *testing.T) {
	r := apply.Report{PlanHash: "sha256:p", Registries: []apply.RegistryReport{
		{Name: "idle", Status: apply.StatusNotAuthorized, Counts: map[apply.Outcome]int{}, Message: "deployment: --apply not set"},
		{Name: "main", Status: apply.StatusApplied, Counts: map[apply.Outcome]int{apply.OutcomeChanged: 1}, Results: []apply.Result{
			{Action: apply.Action{Repository: "app", Digest: core.Digest("sha256:" + strings.Repeat("c", 64)), Kind: apply.KindDelete, Tags: []string{"v1"}}, Outcome: apply.OutcomeChanged, Message: "now in use"},
		}},
	}}
	var b bytes.Buffer
	if err := RenderApply(&b, r, Options{Format: FormatTable}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{"idle: not-authorized\n", "main: applied (skipped-changed=1)", "app          v1                   sha256:cccccccccccc", "now in use"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, strings.Repeat("c", 20)) {
		t.Errorf("digests must be abbreviated:\n%s", out)
	}
}

func TestApplyMarkdown(t *testing.T) {
	r := apply.Report{PlanHash: "sha256:p", Interrupted: true, Disclaimer: "Use at your own risk.", Registries: []apply.RegistryReport{
		{Name: "idle", Status: apply.StatusNotAuthorized, Message: "deployment: --apply not set"},
		{Name: "main", Status: apply.StatusApplied, Counts: map[apply.Outcome]int{apply.OutcomeChanged: 1, apply.OutcomeDeleted: 1}, Results: []apply.Result{
			{Action: apply.Action{Repository: "app", Digest: core.Digest("sha256:" + strings.Repeat("c", 64)), Kind: apply.KindDelete, Tags: []string{"v1"}}, Outcome: apply.OutcomeChanged, Message: "tag v1 | moved"},
			{Action: apply.Action{Repository: "app", Digest: core.Digest("sha256:" + strings.Repeat("d", 64)), Kind: apply.KindDelete}, Outcome: apply.OutcomeDeleted},
		}},
	}}
	var b bytes.Buffer
	if err := RenderApply(&b, r, Options{Format: FormatMarkdown}); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, want := range []string{
		"# tidekeeper apply", "- **Interrupted**", "## Registry `idle`", "- Status: **not-authorized**",
		"- Status: **applied** (deleted=1 skipped-changed=1)", "| Outcome | Kind |",
		"| skipped-changed | delete | `app` | v1 | `sha256:cccccccccccc` | tag v1 \\| moved |", "> Use at your own risk.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "dddddddddddd") || strings.Count(out, "| Outcome |") != 1 {
		t.Errorf("deleted actions only with Verbose; a table only where there are rows:\n%s", out)
	}
}
