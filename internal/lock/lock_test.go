//go:build unix

package lock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
)

func TestName(t *testing.T) {
	n := Name("oci", "registry.example.com")
	if len(n) != len("tidekeeper-")+10 || n == Name("oci", "other.example.com") || n != Name("oci", "registry.example.com") {
		t.Fatal(n)
	}
}

func TestFileLockIsExclusive(t *testing.T) {
	l := File{Dir: filepath.Join(t.TempDir(), "locks")}
	ctx := context.Background()
	_, release, err := l.Acquire(ctx, "oci", "r.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.Acquire(ctx, "oci", "r.example.com"); !errors.Is(err, apply.ErrLocked) {
		t.Fatalf("second holder: %v", err)
	}
	_, other, err := l.Acquire(ctx, "oci", "other.example.com")
	if err != nil {
		t.Fatalf("another registry is independent: %v", err)
	}
	other()
	release()
	_, again, err := l.Acquire(ctx, "oci", "r.example.com")
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	again()
	if fi, err := os.Stat(l.Dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("lock dir: %v %v", fi, err)
	}
}

func TestStateDir(t *testing.T) {
	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	if d, _ := StateDir(env(map[string]string{"XDG_STATE_HOME": "/state", "HOME": "/home/u"})); d != "/state/tidekeeper/locks" {
		t.Fatal(d)
	}
	if d, _ := StateDir(env(map[string]string{"XDG_STATE_HOME": "relative", "HOME": "/home/u"})); d != "/home/u/.local/state/tidekeeper/locks" {
		t.Fatal(d)
	}
}
