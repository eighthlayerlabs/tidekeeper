//go:build security

package security

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	user     = "ci"
	password = "Sup3r-S3cret-Registry-Pass-42"
)

// hostileRegistry asks for basic auth, then answers every authenticated
// request with an error that echoes the credentials back: the
// Authorization header and the decoded password.
func hostileRegistry(t *testing.T) *recorder {
	return newRecorder(t, func(w http.ResponseWriter, r *http.Request) {
		h := r.Header.Get("Authorization")
		if h == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="hostile"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, pass, _ := r.BasicAuth()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprintf(w, `{"errors":[{"code":"DENIED","message":"you sent %s, that is %s"}]}`, h, pass)
	})
}

func hostileConfig(t *testing.T, endpoint string) string {
	dir := t.TempDir()
	return write(t, dir, "config.yaml", fmt.Sprintf(`version: 1
provider: oci
registries:
  - name: hostile
    endpoint: %s
    authRef: {authType: basic, params: {username: %s}, secretRefs: {password: {env: TK_SEC_PASSWORD}}}
    transport: {plainHTTP: {reason: loopback test registry}}
    discovery: {repositories: [app]}
    acknowledgeUnmonitoredClusters: {reason: security test}
    rules: [{id: old, delete: {olderThanDays: 30}}]
`, endpoint, user))
}

// TestSecretsNeverLeak: a secret value never reaches stdout, stderr or a
// report file, even when the registry echoes it (and its Authorization
// header) in an error message, at debug level, in JSON and text logs.
func TestSecretsNeverLeak(t *testing.T) {
	reg := hostileRegistry(t)
	cfg := hostileConfig(t, reg.host())
	env := map[string]string{"TK_SEC_PASSWORD": password}
	basic := base64.StdEncoding.EncodeToString([]byte(user + ":" + password))
	planFile := filepath.Join(t.TempDir(), "plan.json")

	var all strings.Builder
	for _, args := range [][]string{
		{"validate", "--config", cfg},
		{"explain", "--config", cfg},
		{"preflight", "--config", cfg, "--log-level", "debug"},
		{"inventory", "--config", cfg, "--log-level", "debug"},
		{"plan", "--config", cfg, "--log-level", "debug", "--output-file", planFile},
		{"plan", "--config", cfg, "--log-level", "debug", "--log-format", "text", "--output-format", "table"},
		{"plan", "--config", cfg, "--output-format", "markdown"},
		{"apply", "--config", cfg, "--log-level", "debug"},
	} {
		stdout, stderr, _ := run(t, env, args...)
		fmt.Fprintf(&all, "$ %s\n%s\n%s\n", strings.Join(args, " "), stdout, stderr)
	}
	b, err := os.ReadFile(planFile)
	if err != nil {
		t.Fatal(err)
	}
	all.Write(b)

	if len(reg.seen()) == 0 {
		t.Fatal("the registry was never contacted: the test proves nothing")
	}
	out := all.String()
	for _, leak := range []string{password, basic} {
		if strings.Contains(out, leak) {
			t.Fatalf("secret leaked (%q):\n%s", leak, out)
		}
	}
	if !strings.Contains(out, "[REDACTED]") {
		t.Fatalf("the echoed credentials should show as [REDACTED]:\n%s", out)
	}
}

// TestSecretFilePermissions (ADR 0030): a secret file readable by other
// users is a warning, and an error with strictSecretFilePermissions.
func TestSecretFilePermissions(t *testing.T) {
	dir := t.TempDir()
	secret := write(t, dir, "password", password)
	if err := os.Chmod(secret, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := func(strict bool) string {
		return write(t, dir, "config.yaml", fmt.Sprintf(`version: 1
provider: oci
strictSecretFilePermissions: %v
registries:
  - name: main
    endpoint: registry.example.com
    authRef: {authType: basic, params: {username: ci}, secretRefs: {password: {file: password}}}
    acknowledgeUnmonitoredClusters: {reason: security test}
    rules: [{id: old, delete: {olderThanDays: 30}}]
`, strict))
	}
	out, _, code := run(t, nil, "validate", "--config", cfg(false))
	if code != 0 || !strings.Contains(out, "secret-permissions") {
		t.Errorf("0644 warns: exit %d\n%s", code, out)
	}
	out, _, code = run(t, nil, "validate", "--config", cfg(true))
	if code != 40 || !strings.Contains(out, "secret-permissions") {
		t.Errorf("0644 fails with strictSecretFilePermissions: exit %d\n%s", code, out)
	}
	if strings.Contains(out, password) {
		t.Errorf("the secret file's content is never printed:\n%s", out)
	}
}
