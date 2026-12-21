package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/file"
)

// inventoryProvider serves a fixed inventory as if it were a live registry.
type inventoryProvider struct{ inv core.Inventory }

func (p inventoryProvider) ListRepositories(context.Context) ([]string, error) {
	var names []string
	for _, r := range p.inv.Repositories {
		names = append(names, r.Name)
	}
	return names, nil
}

func (p inventoryProvider) ListManifests(_ context.Context, repo string) ([]core.Manifest, error) {
	for _, r := range p.inv.Repositories {
		if r.Name == repo {
			return r.Manifests, nil
		}
	}
	return nil, providers.ErrRepositoryNotFound
}

func (inventoryProvider) Delete(context.Context, string, core.Digest) (providers.Outcome, error) {
	return "", errors.New("not used")
}

func (inventoryProvider) Untag(context.Context, string, string) (providers.Outcome, error) {
	return "", errors.New("not used")
}

// liveBinary lists "main" from the plan fixture inventory; "mirror" fails.
func liveBinary(t *testing.T) Binary {
	t.Helper()
	invs, err := file.Load(fixtures + "inventory.json")
	if err != nil {
		t.Fatal(err)
	}
	factory := func(r *config.Registry, _ providers.Env) (providers.Provider, error) {
		if r.Name == "mirror" {
			return nil, errors.New("mirror unreachable")
		}
		return inventoryProvider{invs[r.Name]}, nil
	}
	return Binary{Name: "tidekeeper-oci", Providers: []string{"oci"}, Adapters: map[string]providers.Factory{"oci": factory}}
}

func runWith(t *testing.T, b Binary, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	rt := Runtime{Stdout: &out, Stderr: &errb, Clock: clock.Fixed(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)), LookupEnv: fixtureEnv(nil)}
	code := RunWith(b, args, rt)
	return out.String(), errb.String(), code
}

// TestLivePlanMatchesInventoryFilePlan: listing through an adapter yields the
// same decisions as planning from the exported inventory.
func TestLivePlanMatchesInventoryFilePlan(t *testing.T) {
	live, stderr, code := runWith(t, liveBinary(t), "plan", "--config", fixtures+"config.yaml", "--registry", "main")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	offline, _, _ := runCmd(t, nil, "plan", "--config", fixtures+"config.yaml", "--registry", "main", "--inventory-file", fixtures+"inventory.json")
	if live != offline {
		t.Fatal("live and inventory-file plans differ")
	}
}

func TestLivePlanIsolatesFailingRegistry(t *testing.T) {
	out, stderr, code := runWith(t, liveBinary(t), "plan", "--config", fixtures+"config.yaml")
	if code != ExitPartial {
		t.Fatalf("exit %d, want %d", code, ExitPartial)
	}
	if !strings.Contains(out, "mirror unreachable") || !strings.Contains(stderr, "registry listing failed") {
		t.Fatalf("failure must be reported in the plan and the logs:\n%s\n%s", out, stderr)
	}
}

func TestPlanWithoutAdapterFailsEveryRegistry(t *testing.T) {
	out, _, code := runWith(t, oci, "plan", "--config", fixtures+"config.yaml")
	if code != ExitRegistry || !strings.Contains(out, "no live adapter") {
		t.Fatalf("exit %d: %s", code, out)
	}
}

func TestInventoryCommand(t *testing.T) {
	out, _, code := runWith(t, liveBinary(t), "inventory", "--config", fixtures+"config.yaml")
	if code != ExitPartial {
		t.Fatalf("exit %d", code)
	}
	invs, err := file.Decode(strings.NewReader(out))
	if err != nil || len(invs) != 1 || len(invs["main"].Repositories) == 0 {
		t.Fatalf("%v %v", invs, err)
	}
	out, _, code = runWith(t, liveBinary(t), "inventory", "--config", fixtures+"config.yaml", "--registry", "main", "--pretty")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, "\n  ") {
		t.Fatalf("exit %d: %s", code, out)
	}
	if _, _, code := runWith(t, liveBinary(t), "inventory"); code != ExitUsage {
		t.Fatalf("missing --config: exit %d", code)
	}
}
