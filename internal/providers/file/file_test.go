package file

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	got, err := Decode(strings.NewReader(`{"inventories":[{"registry":"a","repositories":[{"name":"x","manifests":[]}]}]}`))
	if err != nil || len(got) != 1 || got["a"].Repositories[0].Name != "x" {
		t.Fatalf("got %v %v", got, err)
	}
	for _, bad := range []string{`{"inventories":[{"registry":"a"},{"registry":"a"}]}`, `{"unknown":1}`, `[`} {
		if _, err := Decode(strings.NewReader(bad)); err == nil {
			t.Errorf("%s: expected error", bad)
		}
	}
}

func TestLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "inv.json")
	if err := os.WriteFile(p, []byte(`{"inventories":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p + ".missing"); err == nil {
		t.Fatal("missing file must fail")
	}
}
