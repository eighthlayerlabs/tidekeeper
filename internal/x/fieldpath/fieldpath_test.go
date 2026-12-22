package fieldpath

import (
	"encoding/json"
	"fmt"
	"testing"
)

const doc = `{"spec":{"workflowSpec":{"templates":[
  {"name":"a","container":{"image":"img-a"}},
  {"name":"steps"},
  {"name":"b","container":{"image":"img-b"}}]},
  "jobTargetRef":{"template":{"spec":{"containers":[{"image":"c"}]}}},
  "scalar":"x"}}`

func TestFind(t *testing.T) {
	var v any
	if err := json.Unmarshal([]byte(doc), &v); err != nil {
		t.Fatal(err)
	}
	tests := map[string]string{
		"spec.workflowSpec.templates[*].container.image": "[img-a img-b]",
		"spec.jobTargetRef.template.spec":                `[map[containers:[map[image:c]]]]`,
		"spec.missing.image":                             "[]",
		"spec.scalar.image":                              "[]",
		"spec.scalar[*]":                                 "[]",
		"spec":                                           "",
	}
	for path, want := range tests {
		p, err := Parse(path)
		if err != nil {
			t.Fatal(err)
		}
		got := fmt.Sprint(p.Find(v))
		if want != "" && got != want {
			t.Errorf("%s: got %s want %s", path, got, want)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{"", ".a", "a..b", "a[0]", "a[*][*]", "a b", "$.a", "a.*"} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func FuzzParseFind(f *testing.F) {
	f.Add("spec.templates[*].container.image")
	f.Fuzz(func(_ *testing.T, s string) {
		p, err := Parse(s)
		if err != nil {
			return
		}
		var v any
		_ = json.Unmarshal([]byte(doc), &v)
		_ = p.Find(v) // must not panic
	})
}
