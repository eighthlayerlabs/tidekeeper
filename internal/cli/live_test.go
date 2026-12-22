package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/file"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// inventoryProvider serves a fixed inventory as if it were a live registry.
type inventoryProvider struct {
	inv  core.Inventory
	host string
}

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

// inventoryProvider passes preflight: it answers on a local plain-HTTP
// listener and grants delete.
func (p inventoryProvider) Endpoint() providers.Endpoint {
	return providers.Endpoint{Host: p.host, PlainHTTP: true}
}

func (inventoryProvider) Ping(context.Context) (time.Time, error) {
	return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC), nil
}

func (p inventoryProvider) RepositoryExists(_ context.Context, repo string) (bool, error) {
	_, err := p.ListManifests(context.Background(), repo)
	return err == nil, nil
}

func (inventoryProvider) DeletePermission(context.Context, string) (providers.Permission, string, error) {
	return providers.PermissionGranted, "test", nil
}

// liveBinary lists "main" from the plan fixture inventory; "mirror" fails.
func liveBinary(t *testing.T) Binary {
	t.Helper()
	invs, err := file.Load(fixtures + "inventory.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	factory := func(r *config.Registry, _ providers.Env) (providers.Provider, error) {
		if r.Name == "mirror" {
			return nil, errors.New("mirror unreachable")
		}
		return inventoryProvider{inv: invs[r.Name], host: host}, nil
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
// same decisions as planning from the exported inventory; only the offline
// plan is blocked (phase 6 did not run).
func TestLivePlanMatchesInventoryFilePlan(t *testing.T) {
	live, stderr, code := runWith(t, liveBinary(t), "plan", "--config", fixtures+"config.yaml", "--registry", "main")
	if code != ExitOK {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	offline, _, _ := runCmd(t, nil, "plan", "--config", fixtures+"config.yaml", "--registry", "main", "--inventory-file", fixtures+"inventory.json")
	var lp, op plan.Plan
	if json.Unmarshal([]byte(live), &lp) != nil || json.Unmarshal([]byte(offline), &op) != nil {
		t.Fatal("plans must be JSON")
	}
	if !reflect.DeepEqual(lp.Registries[0].Repositories, op.Registries[0].Repositories) {
		t.Fatal("live and inventory-file decisions differ")
	}
	if len(lp.Registries[0].Apply.BlockedBy) != 0 || len(op.Registries[0].Apply.BlockedBy) != 1 {
		t.Fatalf("blockers: live %v offline %v", lp.Registries[0].Apply.BlockedBy, op.Registries[0].Apply.BlockedBy)
	}
}

func TestLivePlanIsolatesFailingRegistry(t *testing.T) {
	out, stderr, code := runWith(t, liveBinary(t), "plan", "--config", fixtures+"config.yaml")
	if code != ExitPartial {
		t.Fatalf("exit %d, want %d", code, ExitPartial)
	}
	if !strings.Contains(out, "mirror unreachable") || !strings.Contains(stderr, "preflight check failed") {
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

func TestPreflightCommand(t *testing.T) {
	out, stderr, code := runWith(t, liveBinary(t), "preflight", "--config", fixtures+"config.yaml")
	if code != ExitPartial {
		t.Fatalf("mirror fails, main passes: exit %d\n%s", code, stderr)
	}
	var rep validate.Report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	ph := rep.Phases[len(rep.Phases)-1]
	if ph.Number != 6 || ph.Status != validate.StatusFail || rep.ExitCode != ExitPartial {
		t.Fatalf("%+v", rep)
	}
	_, _, code = runWith(t, liveBinary(t), "preflight", "--config", fixtures+"config.yaml", "--registry", "main")
	if code != ExitOK {
		t.Fatalf("main alone: exit %d", code)
	}
	_, _, code = runWith(t, liveBinary(t), "preflight", "--config", fixtures+"config.yaml", "--registry", "mirror")
	if code != ExitRegistry {
		t.Fatalf("mirror alone: exit %d", code)
	}
	if _, _, code := runWith(t, liveBinary(t), "preflight"); code != ExitUsage {
		t.Fatalf("missing --config: exit %d", code)
	}
}

func TestCollectUnknownClusterWritesIncompleteSnapshot(t *testing.T) {
	out, _, code := runWith(t, liveBinary(t), "collect", "--config", fixtures+"config.yaml", "--cluster", "nope")
	if code != ExitRegistry || !strings.Contains(out, `"complete": false`) || !strings.Contains(out, `"source": "nope"`) {
		t.Fatalf("exit %d\n%s", code, out)
	}
	for _, args := range [][]string{{"collect"}, {"collect", "--config", "x", "--cluster", "a", "--publish", "no-host:tag"}} {
		if _, _, code := runWith(t, liveBinary(t), args...); code != ExitUsage {
			t.Fatalf("%v: exit %d", args, code)
		}
	}
}
