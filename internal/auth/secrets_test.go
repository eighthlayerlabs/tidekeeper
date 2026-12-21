package auth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

func TestSecret(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("pw", "s3cret\n")
	write("crlf", "s3cret\r\n")
	write("pem", "-----BEGIN X-----\nabc\n-----END X-----\n\n")
	write("empty", "\n")
	env := map[string]string{"SET": "v", "EMPTY": ""}
	r := NewResolver(func(k string) (string, bool) { v, ok := env[k]; return v, ok }, dir)

	tests := []struct {
		ref     config.SecretRef
		want    string
		missing bool
	}{
		{config.SecretRef{Env: "SET"}, "v", false},
		{config.SecretRef{Env: "EMPTY"}, "", true},
		{config.SecretRef{Env: "UNSET"}, "", true},
		{config.SecretRef{File: "pw"}, "s3cret", false},
		{config.SecretRef{File: "crlf"}, "s3cret", false},
		{config.SecretRef{File: "pem"}, "-----BEGIN X-----\nabc\n-----END X-----\n", false},
		{config.SecretRef{File: "empty"}, "", true},
		{config.SecretRef{File: filepath.Join(dir, "pw")}, "s3cret", false},
		{config.SecretRef{}, "", true},
	}
	for _, tt := range tests {
		got, err := r.Secret(tt.ref)
		if got != tt.want || errors.Is(err, ErrMissing) != tt.missing {
			t.Errorf("%+v: got %q, %v", tt.ref, got, err)
		}
	}
	if _, err := r.Secret(config.SecretRef{File: "nope"}); err == nil {
		t.Fatal("missing file must fail")
	}
}

func TestRoleAndParam(t *testing.T) {
	r := NewResolver(func(k string) (string, bool) { return "from-env", k == "U" }, "")
	a := config.AuthRef{Params: map[string]string{"username": "ci"}, SecretRefs: map[string]config.SecretRef{"password": {Env: "U"}}}
	if v, _ := r.ParamOrRole(a, "username"); v != "ci" {
		t.Fatalf("param: %q", v)
	}
	if v, _ := r.Role(a, "password"); v != "from-env" {
		t.Fatalf("role: %q", v)
	}
	if _, err := r.Role(a, "token"); !errors.Is(err, ErrMissing) || !strings.Contains(err.Error(), "secretRefs.token") {
		t.Fatalf("missing role: %v", err)
	}
	a.Params = nil
	a.SecretRefs["username"] = config.SecretRef{Env: "U"}
	if v, _ := r.ParamOrRole(a, "username"); v != "from-env" {
		t.Fatalf("role fallback: %q", v)
	}
}

func TestReadLimited(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big")
	if err := os.WriteFile(p, make([]byte, maxSecretBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readLimited(p); err == nil {
		t.Fatal("oversized file must fail")
	}
}
