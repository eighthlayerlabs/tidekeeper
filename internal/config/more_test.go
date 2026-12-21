package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadClusters(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	ok := write("ok.yaml", "- {name: prod, endpoint: 'https://prod.example.com'}\n- {name: dev, inCluster: true}\n")
	got, err := LoadClusters(ok)
	if err != nil || len(got) != 2 || got[1].Name != "dev" || !got[1].InCluster {
		t.Fatalf("got %+v %v", got, err)
	}
	for name, body := range map[string]string{
		"dup.yaml":     "- {name: a, name: b}\n",
		"unknown.yaml": "- {name: a, color: red}\n",
		"notlist.yaml": "name: a\n",
		"bad.yaml":     "- [\n",
	} {
		if _, err := LoadClusters(write(name, body)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := LoadClusters(filepath.Join(dir, "missing.yaml")); err == nil {
		t.Error("missing file must fail")
	}
}

func TestViewAndSpecificity(t *testing.T) {
	f, _ := Parse([]byte(sampleYAML))
	eff, _ := Resolve(f, &f.Registries[0], "apps/web", Settings{})
	v := View(eff)
	if v["safeguards.minAge"].Value != "14d" || v["safeguards.minAge"].Origin != "repository:apps/*" || v["dryRun"].Value != false {
		t.Fatalf("view: %+v", v)
	}
	if !SameSpecificity("apps/a*", "apps/b*") || SameSpecificity("apps/*", "apps/web") {
		t.Fatal("specificity")
	}
}

func TestReadDocumentErrors(t *testing.T) {
	if _, err := ReadDocument(filepath.Join(t.TempDir(), "nope.yaml")); err == nil || !strings.Contains(err.Error(), "open") {
		t.Fatalf("got %v", err)
	}
	doc, err := ParseDocument([]byte("version: 1\nprovider: oci\nregistries: []\n"))
	if err != nil || doc.Version != 1 {
		t.Fatalf("got %+v %v", doc, err)
	}
	if _, err := Decode(&Document{Generic: map[string]any{"version": 1, "unknown": true}}); err == nil {
		t.Fatal("Decode must be strict")
	}
}

func TestLoadErrorMessage(t *testing.T) {
	e := &LoadError{Problems: []string{"a", "b"}}
	if e.Error() != "invalid configuration input: a; b" {
		t.Fatal(e.Error())
	}
}
