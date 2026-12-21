package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const sampleYAML = `
version: 1
provider: oci
defaults:
  safeguards:
    minKeep: 5
registries:
  - name: main
    endpoint: registry.example.com
    authRef: {authType: basic, secretRefs: {password: {env: REGISTRY_PASSWORD}}}
    dryRun: false
    rules:
      - delete: {olderThanDays: 30}
    repositories:
      - match: "apps/*"
        safeguards: {minAge: 14d}
      - match: "apps/web"
        protectedTags: ["prod-*"]
`

const sampleJSON = `{"version":1,"provider":"oci","defaults":{"safeguards":{"minKeep":5}},
"registries":[{"name":"main","endpoint":"registry.example.com",
"authRef":{"authType":"basic","secretRefs":{"password":{"env":"REGISTRY_PASSWORD"}}},
"dryRun":false,"rules":[{"delete":{"olderThanDays":30}}],
"repositories":[{"match":"apps/*","safeguards":{"minAge":"14d"}},{"match":"apps/web","protectedTags":["prod-*"]}]}]}`

func TestYAMLAndJSONAreEquivalent(t *testing.T) {
	y, err := Parse([]byte(sampleYAML))
	if err != nil {
		t.Fatal(err)
	}
	j, err := Parse([]byte(sampleJSON))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(y, j) {
		t.Fatalf("YAML and JSON decode differently:\n%+v\n%+v", y, j)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, input, want string
	}{
		{"duplicate key with lines", "version: 1\nprovider: oci\nprovider: acr\nregistries: []\n", `duplicate key "provider" at the top level (lines 2 and 3)`},
		{"nested duplicate", "version: 1\nregistries:\n  - name: a\n    name: b\n", `duplicate key "name" at registries[0]`},
		{"json duplicate", `{"version":1,"version":1}`, `duplicate key "version"`},
		{"unknown field", "version: 1\nprovidr: oci\n", `unknown field "providr"`},
		{"version not an integer", "version: one\n", "not an integer"},
		{"wrong type", "version: 1\nregistries: x\n", "decode"},
		{"not a mapping", "- a\n- b\n", "mapping"},
		{"unsupported version", "version: 2\nregistries: []\n", "version 2 is not supported"},
		{"not yaml", "version: [\n", "parse"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.input))
			var le *LoadError
			if !errors.As(err, &le) || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want LoadError containing %q, got %v", tt.want, err)
			}
		})
	}
}

func TestLoadFileLimits(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.yaml")
	if err := os.WriteFile(big, make([]byte, MaxFileSize+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(big); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Fatalf("got %v", err)
	}
	if _, err := Load(filepath.Join(dir, "missing.yaml")); err == nil {
		t.Fatal("missing file must fail")
	}
	ok := filepath.Join(dir, "ok.yaml")
	if err := os.WriteFile(ok, []byte(sampleYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(ok); err != nil {
		t.Fatal(err)
	}
}

func TestResolveHierarchyAndOrigins(t *testing.T) {
	f, err := Parse([]byte(sampleYAML))
	if err != nil {
		t.Fatal(err)
	}
	r := &f.Registries[0]
	eff, err := Resolve(f, r, "apps/web", Settings{})
	if err != nil {
		t.Fatal(err)
	}
	s := eff.Settings
	if *s.DryRun || !*s.ProtectInUse || *s.Safeguards.MinKeep != 5 || *s.Safeguards.MinAge != "14d" || (*s.ProtectedTags)[0] != "prod-*" {
		t.Fatalf("unexpected effective settings: %+v / %+v", s, s.Safeguards)
	}
	want := map[string]string{
		"dryRun": OriginRegistry, "protectInUse": OriginBinary, "safeguards.minKeep": OriginDefaults,
		"safeguards.minAge": "repository:apps/*", "protectedTags": "repository:apps/web", "rules": OriginRegistry,
		"safeguards.maxDeletePercent": OriginBinary,
	}
	for k, v := range want {
		if eff.Origins[k] != v {
			t.Errorf("origin of %s = %q, want %q", k, eff.Origins[k], v)
		}
	}
	other, _ := Resolve(f, r, "lib/x", Settings{})
	if *other.Settings.Safeguards.MinAge != "7d" || other.Origins["safeguards.minAge"] != OriginBinary {
		t.Fatalf("non-matching repository must not inherit overrides: %+v", other.Origins)
	}
}

func TestResolveDoesNotMutateFile(t *testing.T) {
	f, _ := Parse([]byte(sampleYAML))
	before := *f.Defaults.Safeguards.MinKeep
	_, _ = Resolve(f, &f.Registries[0], "apps/web", Settings{Safeguards: &SafeguardsSpec{MinKeep: ptr(50)}})
	if *f.Defaults.Safeguards.MinKeep != before {
		t.Fatal("Resolve mutated the parsed file")
	}
}

func TestMatchRepositorySpecificity(t *testing.T) {
	ov := []RepositoryOverride{{Match: "*/*"}, {Match: "apps/web"}, {Match: "apps/*"}, {Match: "apps/w*"}}
	got, err := MatchRepository(ov, "apps/web")
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, o := range got {
		order = append(order, o.Match)
	}
	if strings.Join(order, ",") != "*/*,apps/*,apps/w*,apps/web" {
		t.Fatalf("order %v", order)
	}
	if _, err := MatchRepository([]RepositoryOverride{{Match: "apps/*b"}, {Match: "apps/w*"}}, "apps/web"); err != nil {
		t.Fatalf("different literal prefixes are not ambiguous: %v", err)
	}
	if _, err := MatchRepository([]RepositoryOverride{{Match: "apps/*eb"}, {Match: "apps/*b"}}, "apps/web"); err == nil {
		t.Fatal("same specificity must be ambiguous")
	}
}

func TestEnvOverridesOnlyTighten(t *testing.T) {
	f, _ := Parse([]byte(sampleYAML))
	env := map[string]string{EnvMinKeep: "2", EnvMinAge: "30d", EnvMaxDeletePercent: "10", EnvMaxDeletePerRun: "9999"}
	o, err := EnvOverrides(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if err != nil {
		t.Fatal(err)
	}
	eff, _ := Resolve(f, &f.Registries[0], "lib/x", o)
	g := eff.Settings.Safeguards
	if *g.MinKeep != 5 || *g.MinAge != "30d" || *g.MaxDeletePercent != 10 || *g.MaxDeletePerRun != 500 {
		t.Fatalf("env must only tighten: %+v %+v %+v %+v", *g.MinKeep, *g.MinAge, *g.MaxDeletePercent, *g.MaxDeletePerRun)
	}
	if eff.Origins["safeguards.minAge"] != OriginEnv || eff.Origins["safeguards.minKeep"] != OriginDefaults {
		t.Fatalf("origins: %v", eff.Origins)
	}
	for k, v := range map[string]string{EnvMinKeep: "-1", EnvMaxDeletePercent: "101", EnvMinAge: "soon"} {
		if _, err := EnvOverrides(func(n string) (string, bool) { return v, n == k }); err == nil {
			t.Errorf("%s=%s must be rejected", k, v)
		}
	}
}

func TestToDecision(t *testing.T) {
	f, _ := Parse([]byte(sampleYAML))
	eff, _ := Resolve(f, &f.Registries[0], "apps/web", Settings{})
	s, err := ToDecision(eff, []string{"apps/web:stable", "apps/web@sha256:abc", "lib/*:x"}, "apps/web", "registries[0].rules")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Rules) != 1 || s.Safeguards.MinAge != 14*24*time.Hour || s.Safeguards.MinKeep != 5 || !s.ProtectInUse {
		t.Fatalf("got %+v", s)
	}
	if strings.Join(s.ProtectedReferences, ",") != "stable,sha256:abc" || s.ProtectRepository {
		t.Fatalf("refs %v", s.ProtectedReferences)
	}
	all, _ := ToDecision(eff, []string{"apps/*"}, "apps/web", "rules")
	if !all.ProtectRepository {
		t.Fatal("a bare repository pattern protects the whole repository")
	}
}

func TestDeleteAllOptIns(t *testing.T) {
	mk := func(rule string, extra string) Effective {
		f, err := Parse([]byte("version: 1\nprovider: oci\nregistries:\n  - name: r\n    endpoint: r.example.com\n    authRef: {authType: basic}\n    rules: [" + rule + "]\n" + extra))
		if err != nil {
			t.Fatal(err)
		}
		eff, _ := Resolve(f, &f.Registries[0], "x", Settings{})
		return eff
	}
	tests := []struct {
		name, rule, extra, wantErr string
	}{
		{"delete all needs opt-in", "{delete: {all: true}}", "", "allowDeleteAll"},
		{"delete all with opt-in", "{delete: {all: true}}", "    allowDeleteAll: true\n", ""},
		{"legacy save_ needs opt-in", "{strategy: save_by_tags, params: {tagsAffected: [a]}}", "", "allowDeleteAll"},
		{"tags only needs opt-in", "{delete: {tagPrefix: feature-}}", "", "allowDeleteAllByTags"},
		{"tags with age is bounded", "{delete: {tagPrefix: feature-, olderThanDays: 7}}", "", ""},
		{"untagged is bounded by nature", "{delete: {untagged: true}}", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ToDecision(mk(tt.rule, tt.extra), nil, "x", "rules")
			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("got %v, want error containing %q", err, tt.wantErr)
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(sampleYAML))
	f.Add([]byte(sampleJSON))
	f.Add([]byte("version: 1\na: &x 1\nb: *x\n"))
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = Parse(data)
	})
}
