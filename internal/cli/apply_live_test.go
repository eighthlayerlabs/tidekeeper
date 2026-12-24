package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// deletingProvider is inventoryProvider plus recorded mutations and tag
// resolution, enough for apply.
type deletingProvider struct {
	inventoryProvider
	mu      *sync.Mutex
	deleted *[]core.Digest
}

func (p deletingProvider) Delete(_ context.Context, _ string, d core.Digest) (providers.Outcome, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	*p.deleted = append(*p.deleted, d)
	return providers.Deleted, nil
}

func (p deletingProvider) Untag(context.Context, string, string) (providers.Outcome, error) {
	return providers.Untagged, nil
}

func (p deletingProvider) ResolveTag(_ context.Context, repo, tag string) (core.Digest, error) {
	ms, err := p.ListManifests(context.Background(), repo)
	if err != nil {
		return "", err
	}
	for _, m := range ms {
		for _, t := range m.Tags {
			if t.Name == tag {
				return m.Digest, nil
			}
		}
	}
	return "", fmt.Errorf("tag %s: %w", tag, providers.ErrNotFound)
}

func (p deletingProvider) ManifestExists(ctx context.Context, repo string, d core.Digest) (bool, error) {
	ms, err := p.ListManifests(ctx, repo)
	if err != nil {
		return false, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range ms {
		if m.Digest == d && !slices.Contains(*p.deleted, d) {
			return true, nil
		}
	}
	return false, nil
}

var _ providers.TagResolver = deletingProvider{}

func applyBinary(t *testing.T) (Binary, *[]core.Digest) {
	t.Helper()
	b := liveBinary(t)
	inner := b.Adapters["oci"]
	deleted := &[]core.Digest{}
	mu := &sync.Mutex{}
	b.Adapters = map[string]providers.Factory{"oci": func(r *config.Registry, env providers.Env) (providers.Provider, error) {
		p, err := inner(r, env)
		if err != nil {
			return nil, err
		}
		return deletingProvider{inventoryProvider: p.(inventoryProvider), mu: mu, deleted: deleted}, nil
	}}
	return b, deleted
}

func runApplyCLI(t *testing.T, b Binary, state string, args ...string) (apply.Report, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	rt := Runtime{
		Stdout: &out, Stderr: &errb, Clock: clock.Fixed(time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)),
		LookupEnv: fixtureEnv(map[string]string{"XDG_STATE_HOME": state}),
	}
	code := RunWith(b, args, rt)
	var r apply.Report
	if out.Len() > 0 && strings.HasPrefix(out.String(), "{") {
		if err := json.Unmarshal(out.Bytes(), &r); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
	}
	return r, errb.String(), code
}

func TestApplyCommand(t *testing.T) {
	b, deleted := applyBinary(t)
	state := t.TempDir()
	cfg := fixtures + "config.yaml"

	r, stderr, code := runApplyCLI(t, b, state, "apply", "--config", cfg, "--registry", "main")
	if code != ExitOK || r.Registries[0].Status != apply.StatusNotAuthorized || len(*deleted) != 0 {
		t.Fatalf("one key: exit %d %+v\n%s", code, r.Registries, stderr)
	}
	r, stderr, code = runApplyCLI(t, b, state, "apply", "--config", cfg, "--registry", "main", "--apply")
	if code != ExitOK || r.Registries[0].Status != apply.StatusApplied || len(*deleted) == 0 || len(*deleted) != r.Registries[0].Counts[apply.OutcomeDeleted] {
		t.Fatalf("both keys: exit %d %+v deleted %v\n%s", code, r.Registries, *deleted, stderr)
	}
	// Every registry, "mirror" unreachable: partial.
	if _, _, code := runApplyCLI(t, b, state, "apply", "--config", cfg, "--apply"); code != ExitPartial {
		t.Fatalf("with a failing registry: exit %d", code)
	}
}

func TestApplyCommandReviewedPlan(t *testing.T) {
	b, deleted := applyBinary(t)
	state, dir := t.TempDir(), t.TempDir()
	cfg := fixtures + "config.yaml"
	planFile := filepath.Join(dir, "plan.json")
	if _, stderr, code := runWith(t, b, "plan", "--config", cfg, "--registry", "main", "--output-file", planFile); code != ExitOK {
		t.Fatalf("plan: %d %s", code, stderr)
	}
	raw, err := os.ReadFile(planFile)
	if err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.json")
	for name, content := range map[string][]byte{
		"tampered":  bytes.Replace(raw, []byte(`"decision":"keep"`), []byte(`"decision":"delete"`), 1),
		"not json":  []byte("nope"),
		"unknown":   bytes.Replace(raw, []byte(`{"schemaVersion"`), []byte(`{"extra":1,"schemaVersion"`), 1),
		"missing":   nil,
		"truncated": raw[:len(raw)/2],
	} {
		path := bad
		if content == nil {
			path = filepath.Join(dir, "does-not-exist.json")
		} else if err := os.WriteFile(bad, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, code := runApplyCLI(t, b, state, "apply", "--config", cfg, "--registry", "main", "--apply", "--plan-file", path); code != ExitApply || len(*deleted) != 0 {
			t.Fatalf("%s plan file: exit %d, deleted %v", name, code, *deleted)
		}
	}
	r, stderr, code := runApplyCLI(t, b, state, "apply", "--config", cfg, "--registry", "main", "--apply", "--plan-file", planFile, "--output-format", "table")
	if code != ExitOK || len(*deleted) == 0 {
		t.Fatalf("reviewed: exit %d %+v\n%s", code, r, stderr)
	}
}

func TestApplyCommandUsageErrors(t *testing.T) {
	b, _ := applyBinary(t)
	for _, args := range [][]string{
		{"apply"},
		{"apply", "--config", fixtures + "config.yaml", "--inventory-file", "x.json"},
		{"apply", "--config", fixtures + "config.yaml", "--reference-time", "2026-12-01T00:00:00Z"},
	} {
		if _, _, code := runApplyCLI(t, b, t.TempDir(), args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}
