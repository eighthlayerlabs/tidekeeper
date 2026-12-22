package config

import (
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/schema"
)

func schemaErrors(t *testing.T, yaml string) []SchemaError {
	t.Helper()
	doc, err := ParseDocument([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	errs, err := ValidateSchema(doc)
	if err != nil {
		t.Fatal(err)
	}
	return errs
}

func TestSampleIsSchemaValid(t *testing.T) {
	if errs := schemaErrors(t, sampleYAML); len(errs) != 0 {
		t.Fatalf("sample must be valid: %+v", errs)
	}
}

func TestSchemaErrorsAreLocatedAndReadable(t *testing.T) {
	errs := schemaErrors(t, "version: 1\nprovider: nope\nextra: 1\nregistries:\n  - name: Bad_Name\n    endpoint: r.example.com\n    authRef: {authType: basic}\n    rules:\n      - keep: {tagRegex: x}\n        delete: {all: true}\n      - delete: {olderThan: 1 week, largerThan: '100'}\n    repositories:\n      - match: x\n        bogus: true\n")
	got := map[string]string{}
	for _, e := range errs {
		got[e.Path] = e.Message
	}
	want := map[string]string{
		"(root)":                                   "additional properties 'extra' not allowed",
		"registries[0].repositories[0].bogus":      "unknown field",
		"registries[0].rules[0]":                   "set exactly one of keep, delete or strategy",
		"registries[0].rules[1].delete.largerThan": "invalid size",
		"registries[0].rules[1].delete.olderThan":  "invalid duration",
		"registries[0].name":                       "does not match pattern",
		"provider":                                 "value must be one of",
	}
	for path, frag := range want {
		if !strings.Contains(got[path], frag) {
			t.Errorf("%s: got %q, want it to contain %q", path, got[path], frag)
		}
	}
	if _, ok := got["registries[0].rules"]; ok {
		t.Error("collateral 'unknown field' on rules must be dropped")
	}
}

// TestFailingSiblingDoesNotMakeValidFieldsUnknown: a typo inside rules
// fails the settings branch of the registry; dryRun, declared in the same
// branch, must not be reported as unknown (found by the docs recordings).
func TestFailingSiblingDoesNotMakeValidFieldsUnknown(t *testing.T) {
	errs := schemaErrors(t, "version: 1\nprovider: oci\nregistries:\n  - name: main\n    endpoint: r.example.com\n    authRef: {authType: basic}\n    dryRun: false\n    rules:\n      - id: old\n        delete: {olderThanDayz: 30}\n")
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "olderThanDayz") {
		t.Fatalf("want only the typo, got %+v", errs)
	}
	// A truly unknown field next to a real error is still reported once the
	// real error is fixed; alone it is reported directly.
	errs = schemaErrors(t, "version: 1\nprovider: oci\nregistries:\n  - name: main\n    endpoint: r.example.com\n    authRef: {authType: basic}\n    dryRunn: false\n")
	if len(errs) != 1 || errs[0].Path != "registries[0].dryRunn" || errs[0].Message != "unknown field" {
		t.Fatalf("%+v", errs)
	}
}

// TestSchemaMatchesGoStructs keeps the schema and the Go model in sync: every
// JSON field of the config structs is in the schema and vice versa.
func TestSchemaMatchesGoStructs(t *testing.T) {
	var s map[string]any
	if err := json.Unmarshal(schema.ConfigV1, &s); err != nil {
		t.Fatal(err)
	}
	defs := s["$defs"].(map[string]any)
	props := func(def string) []string {
		d := defs[def].(map[string]any)
		var keys []string
		if own, ok := d["properties"].(map[string]any); ok {
			keys = mapKeys(own)
		}
		if def == "registry" || def == "repositoryOverride" || def == "settings" {
			keys = append(keys, mapKeys(defs["settingsProperties"].(map[string]any)["properties"].(map[string]any))...)
		}
		sort.Strings(keys)
		return keys
	}
	cases := map[string]any{
		"registry": Registry{}, "repositoryOverride": RepositoryOverride{}, "settings": Settings{}, "safeguards": SafeguardsSpec{},
		"authRef": AuthRef{}, "secretRef": SecretRef{}, "cluster": Cluster{}, "usageSource": UsageSourceRef{},
		"kubernetesSource": KubernetesSource{}, "snapshotSource": SnapshotSource{}, "externalSource": ExternalSource{},
		"acknowledgement": Acknowledgement{},
	}
	for def, v := range cases {
		if got, want := props(def), jsonFields(reflect.TypeOf(v)); !slices.Equal(got, want) {
			t.Errorf("%s: schema %v != Go %v", def, got, want)
		}
	}
	top := mapKeys(s["properties"].(map[string]any))
	sort.Strings(top)
	if want := jsonFields(reflect.TypeOf(File{})); !slices.Equal(top, want) {
		t.Errorf("top level: schema %v != Go %v", top, want)
	}
}

func mapKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// jsonFields lists the JSON names of a struct, flattening embedded structs.
func jsonFields(t reflect.Type) []string {
	var out []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" {
			out = append(out, jsonFields(f.Type)...)
			continue
		}
		if name != "" && name != "-" {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
