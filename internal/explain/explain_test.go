package explain

import (
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
)

const cfg = `
version: 1
provider: oci
registries:
  - name: main
    endpoint: r.example.com
    authRef: {authType: basic}
    rules: [{id: old, delete: {olderThanDays: 30}}, {id: v, keep: {tagPrefix: v, keepLast: 2}}]
    repositories:
      - {match: "apps/*", safeguards: {minKeep: 9}}
  - name: other
    endpoint: o.example.com
    authRef: {authType: basic}
    rules: [{delete: {all: true}}]
`

func parse(t *testing.T) *config.File {
	t.Helper()
	f, err := config.Parse([]byte(cfg))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestBuildScopes(t *testing.T) {
	ex := Build("c.yaml", parse(t), Options{})
	if len(ex.Registries) != 2 || len(ex.Registries[0].Scopes) != 2 {
		t.Fatalf("got %+v", ex)
	}
	sc := ex.Registries[0].Scopes[1]
	if sc.Scope != "repository:apps/*" || sc.Effective["safeguards.minKeep"].Value != float64(9) || sc.Effective["safeguards.minKeep"].Origin != "repository:apps/*" {
		t.Fatalf("override scope: %+v", sc)
	}
	if len(sc.Rules) != 2 || !strings.HasPrefix(sc.Rules[1].Rule, "keep: tagPrefix=v, newest=2") {
		t.Fatalf("rules: %+v", sc.Rules)
	}
	if ex.Registries[1].Scopes[0].Error == "" {
		t.Fatal("missing allowDeleteAll must surface as a scope error")
	}
}

func TestBuildFilters(t *testing.T) {
	ex := Build("c.yaml", parse(t), Options{Registry: "main", Repository: "apps/web"})
	if len(ex.Registries) != 1 || len(ex.Registries[0].Scopes) != 1 || ex.Registries[0].Scopes[0].Scope != "repository apps/web" {
		t.Fatalf("got %+v", ex)
	}
}

func TestNarrate(t *testing.T) {
	tests := []struct {
		name string
		it   decision.Item
		want []string
	}{
		{
			"keep",
			decision.Item{Decision: core.DecisionKeep, Reason: core.Reason{Kind: "rule", Ref: "v"}, Votes: []core.Vote{{Rule: "old", Action: "delete"}, {Rule: "v", Action: "keep"}}},
			[]string{"rule votes: old=delete, v=keep", "merge: a keep vote wins (rule v)", "final decision: keep"},
		},
		{
			"delete",
			decision.Item{Decision: core.DecisionDelete, Reason: core.Reason{Kind: "rule", Ref: "old"}, Votes: []core.Vote{{Rule: "old", Action: "delete"}}},
			[]string{"merge: no keep vote, so the delete vote of rule old wins"},
		},
		{"untag", decision.Item{Decision: core.DecisionUntag, UntagTags: []string{"a"}, Reason: core.Reason{Kind: "rule", Ref: "d"}}, []string{"no rule voted", "remove surplus tags a"}},
		{"default", decision.Item{Decision: core.DecisionKeep, Reason: core.Reason{Kind: "default", Ref: "default"}}, []string{"kept by default"}},
		{"in use", decision.Item{
			Decision: core.DecisionBlockedInUse, Reason: core.Reason{Kind: "usage", Ref: "in-use"},
			Usage: []core.UsageRef{{Cluster: "c", Namespace: "n", Kind: "Deployment", Name: "w"}},
		}, []string{`usage "in-use" decided: -`, "in use by c/n/deployment w (1 workload(s))"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := strings.Join(Narrate(tt.it), "\n")
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %q in:\n%s", w, got)
				}
			}
		})
	}
}

// TestEnvironmentIsTheLastLayer: explain shows the TIDEKEEPER_* overrides
// that plan and apply use (found by the docs recordings: they were ignored).
// The environment only tightens safeguards, never loosens them.
func TestEnvironmentIsTheLastLayer(t *testing.T) {
	minKeep := func(n int) config.Value {
		ex := Build("c.yaml", parse(t), Options{Registry: "main", Repository: "apps/web", Env: config.Settings{Safeguards: &config.SafeguardsSpec{MinKeep: &n}}})
		return ex.Registries[0].Scopes[0].Effective["safeguards.minKeep"]
	}
	if got := minKeep(12); got.Value != float64(12) || got.Origin != config.OriginEnv {
		t.Fatalf("stricter env value must apply: %+v", got)
	}
	if got := minKeep(5); got.Value != float64(9) || got.Origin != "repository:apps/*" {
		t.Fatalf("looser env value must be ignored: %+v", got)
	}
}
