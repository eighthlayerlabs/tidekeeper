package acr

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

const multiConfig = `version: 1
provider: acr
defaults:
  safeguards: {minKeep: 1, minAge: 1d, maxDeletePercent: 100}
registries:
  - name: prod
    endpoint: prodregistry.azurecr.io
    authRef: {authType: static-token, params: {username: tidekeeper-token}, secretRefs: {token: {env: PROD_TOKEN}}}
    discovery: {repositories: [team/web]}
    acknowledgeUnmonitoredClusters: {reason: test}
    rules: [{delete: {olderThanDays: 30}}]
  - name: legacy
    endpoint: legacyregistry.azurecr.io
    authRef:
      authType: basic
      params: {username: legacyregistry}
      secretRefs: {password: {env: LEGACY_PASSWORD}}
      allowDiscouragedAuth: {reason: admin user until migration}
    discovery: {repositories: [team/web]}
    acknowledgeUnmonitoredClusters: {reason: test}
    rules: [{delete: {olderThanDays: 30}}]
`

// TestMultiRegistryIsolatesFailures plans two ACR registries with different
// authTypes; the one whose credentials are rejected fails alone (exit 80).
func TestMultiRegistryIsolatesFailures(t *testing.T) {
	prod, legacy := newFakeACR(t), newFakeACR(t)
	legacy.pw = "rotated" // the configured admin password is stale
	hosts := map[string]string{"prodregistry.azurecr.io": host(prod.start()), "legacyregistry.azurecr.io": host(legacy.start())}

	factory := func(r *config.Registry, env providers.Env) (providers.Provider, error) {
		cred, err := nativeCredential(r.AuthRef, env)
		if err != nil {
			return nil, err
		}
		return New(Options{Endpoint: hosts[r.Endpoint], PlainHTTP: true, Credential: cred, BlockedRealmPrefixes: []netip.Prefix{}})
	}
	cfg := filepath.Join(t.TempDir(), "acr.yaml")
	if err := os.WriteFile(cfg, []byte(multiConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{"PROD_TOKEN": prod.pw, "LEGACY_PASSWORD": "old-password"}
	var out, errb bytes.Buffer
	rt := cli.Runtime{
		Stdout: &out, Stderr: &errb, Clock: clock.Fixed(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)),
		LookupEnv: func(k string) (string, bool) { v, ok := vars[k]; return v, ok },
	}
	b := cli.Binary{Name: "tidekeeper-acr", Providers: []string{"acr"}, Adapters: map[string]providers.Factory{"acr": factory}}
	code := cli.RunWith(b, []string{"plan", "--config", cfg}, rt)
	if code != cli.ExitPartial {
		t.Fatalf("exit %d, want %d:\n%s", code, cli.ExitPartial, errb.String())
	}
	var p plan.Plan
	if err := json.Unmarshal(out.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, r := range p.Registries {
		status[r.Name] = r.Status
	}
	if status["prod"] != plan.StatusOK || status["legacy"] != plan.StatusFailed {
		t.Fatalf("statuses %v", status)
	}
	if len(p.Registries[0].Repositories) == 0 && len(p.Registries[1].Repositories) == 0 {
		t.Fatal("the healthy registry must be planned")
	}
}
