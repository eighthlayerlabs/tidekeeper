package plan

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

var now = time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)

func cfg(t *testing.T, yaml string) *config.File {
	t.Helper()
	f, err := config.Parse([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

const twoRegistries = `
version: 1
provider: oci
defaults: {safeguards: {minKeep: 0, minAge: 0d, maxDeletePercent: 100}}
registries:
  - name: a
    endpoint: a.example.com
    authRef: {authType: basic}
    dryRun: false
    allowDeleteAll: true
    rules: [{delete: {all: true}}]
  - name: b
    endpoint: b.example.com
    authRef: {authType: basic}
    allowDeleteAll: true
    rules: [{delete: {all: true}}]
`

func inventory(n int) core.Inventory {
	repo := core.Repository{Name: "app"}
	for i := 0; i < n; i++ {
		repo.Manifests = append(repo.Manifests, core.Manifest{Digest: core.Digest(string(rune('a' + i))), Created: now.Add(-48 * time.Hour)})
	}
	return core.Inventory{Repositories: []core.Repository{repo}}
}

func build(t *testing.T, o Options) Plan {
	t.Helper()
	if o.Now.IsZero() {
		o.Now = now
	}
	if o.Usage == nil {
		o.Usage = usage.NewIndex()
	}
	p, err := Build(o)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAuthorizationNeedsBothKeys(t *testing.T) {
	f := cfg(t, twoRegistries)
	inv := map[string]core.Inventory{"a": inventory(1), "b": inventory(1)}
	p := build(t, Options{File: f, Inventories: inv})
	if p.Registries[0].Apply.Authorized || len(p.Registries[0].Apply.MissingKeys) != 1 || p.Registries[0].Apply.MissingKeys[0] != KeyDeployment {
		t.Fatalf("a without --apply: %+v", p.Registries[0].Apply)
	}
	p = build(t, Options{File: f, Inventories: inv, ApplyFlag: true})
	if !p.Registries[0].Apply.Authorized {
		t.Fatal("a with both keys must be authorized")
	}
	if p.Registries[1].Apply.Authorized || p.Registries[1].Apply.MissingKeys[0] != KeyConfig {
		t.Fatalf("b keeps dryRun (binary default true): %+v", p.Registries[1].Apply)
	}
}

func TestFailedRegistryIsIsolated(t *testing.T) {
	p := build(t, Options{
		File: cfg(t, twoRegistries), Inventories: map[string]core.Inventory{"a": inventory(1)},
		InventoryErrors: map[string]error{"b": errors.New("connection refused")},
	})
	if p.Registries[0].Status != StatusOK || p.Registries[1].Status != StatusFailed || p.Registries[1].Reason.Message != "connection refused" {
		t.Fatalf("got %+v", p.Registries)
	}
	if p.Summary.Failed != 1 || p.Summary.Registries != 2 {
		t.Fatalf("summary %+v", p.Summary)
	}
}

func TestRegistryAndGlobalLimits(t *testing.T) {
	f := cfg(t, twoRegistries)
	f.Registries[0].Safeguards = &config.SafeguardsSpec{MaxDeletePerRun: ptr(2)}
	p := build(t, Options{File: f, Inventories: map[string]core.Inventory{"a": inventory(3), "b": inventory(2)}})
	if p.Registries[0].Status != StatusBlocked || p.Registries[0].Summary.ByDecision[core.DecisionDelete] != 0 {
		t.Fatalf("a must be blocked by maxDeletePerRun: %+v", p.Registries[0])
	}
	if p.Registries[1].Status != StatusOK || p.Registries[1].Summary.ByDecision[core.DecisionDelete] != 2 {
		t.Fatalf("b unaffected: %+v", p.Registries[1].Summary)
	}
	f = cfg(t, twoRegistries)
	f.Limits.MaxDeletePerRun = ptr(3)
	p = build(t, Options{File: f, Inventories: map[string]core.Inventory{"a": inventory(2), "b": inventory(2)}})
	if p.Summary.Blocked != 2 || p.Summary.ByDecision[core.DecisionDelete] != 0 {
		t.Fatalf("global limit must block every registry: %+v", p.Summary)
	}
}

func TestRegistryFilterAndConfigError(t *testing.T) {
	p := build(t, Options{File: cfg(t, twoRegistries), Inventories: map[string]core.Inventory{"a": inventory(1), "b": inventory(1)}, Registry: "b"})
	if len(p.Registries) != 1 || p.Registries[0].Name != "b" {
		t.Fatalf("filter: %+v", p.Registries)
	}
	f := cfg(t, twoRegistries)
	f.Registries[0].AllowDeleteAll = nil
	p = build(t, Options{File: f, Inventories: map[string]core.Inventory{"a": inventory(1), "b": inventory(1)}})
	if p.Registries[0].Status != StatusFailed || p.Registries[0].Reason.Ref != "config" {
		t.Fatalf("missing opt-in must fail the registry: %+v", p.Registries[0])
	}
}

func TestHashIsStableAndSensitive(t *testing.T) {
	o := Options{File: cfg(t, twoRegistries), Inventories: map[string]core.Inventory{"a": inventory(2), "b": inventory(1)}}
	a, b := build(t, o), build(t, o)
	if a.PlanHash != b.PlanHash || a.PlanHash == "" {
		t.Fatal("hash must be stable")
	}
	o.Now = now.Add(time.Second)
	if build(t, o).PlanHash == a.PlanHash {
		t.Fatal("hash must change with the reference time")
	}
	if h, _ := Hash(a); h != a.PlanHash {
		t.Fatal("Hash must ignore the stored PlanHash")
	}
}

func TestWarnings(t *testing.T) {
	f := cfg(t, `
version: 1
provider: oci
registries:
  - name: a
    endpoint: a.example.com
    authRef: {authType: basic}
    protectInUse: false
    allowDeletingInUse: {reason: decommissioning}
    acknowledgeNoSafeguards: {reason: test}
    rules: [{id: never, delete: {tagPrefix: zzz, olderThanDays: 1}}, {id: keepall, keep: {all: true}}, {id: old, delete: {olderThanDays: 1}}]
`)
	p := build(t, Options{File: f, Inventories: map[string]core.Inventory{"a": {Repositories: []core.Repository{{Name: "app", Manifests: []core.Manifest{
		{Digest: "x", Tags: []core.Tag{{Name: "v"}}, Created: now.Add(-48 * time.Hour)},
	}}}}}})
	codes := map[string]bool{}
	for _, w := range append(p.Warnings, p.Registries[0].Warnings...) {
		codes[w.Code] = true
	}
	for _, c := range []string{"rollback-history-unprotected", "undeclared-usage-unprotected", "protect-in-use-disabled", "no-safeguards", "rule-matched-nothing", "rule-always-overruled"} {
		if !codes[c] {
			t.Errorf("missing warning %s (got %v)", c, codes)
		}
	}
}

func ptr[T any](v T) *T { return &v }

// TestUntagOnProvidersThatCannot: untagSurplusTags on a provider without
// untag plans skipped-unsupported, never an untag that apply would fail.
func TestUntagOnProvidersThatCannot(t *testing.T) {
	const c = `
version: 1
provider: %s
registries:
  - name: a
    endpoint: a.example.com
    authRef: {authType: basic}
    untagSurplusTags: true
    allowDeleteAllByTags: true
    rules: [{keep: {tags: [v1]}}, {delete: {tags: [old]}}]
`
	inv := core.Inventory{Repositories: []core.Repository{{Name: "app", Manifests: []core.Manifest{
		{Digest: "sha256:aa", Tags: []core.Tag{{Name: "v1"}, {Name: "old"}}, Created: now.Add(-30 * 24 * time.Hour)},
	}}}}
	for prov, want := range map[string]core.Decision{"oci": core.DecisionUntag, "ghcr": core.DecisionSkippedUnsupport} {
		p := build(t, Options{File: cfg(t, fmt.Sprintf(c, prov)), Inventories: map[string]core.Inventory{"a": inv}})
		it := p.Registries[0].Repositories[0].Items[0]
		if it.Decision != want || p.Registries[0].Repositories[0].Summary.ByDecision[want] != 1 {
			t.Errorf("%s: want %s, got %s (%+v)", prov, want, it.Decision, it.Reason)
		}
	}
}
