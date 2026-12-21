package providers

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

type fakeProvider struct {
	catalog []string
	listErr error
	failOn  string
}

func (f *fakeProvider) ListRepositories(context.Context) ([]string, error) {
	return f.catalog, f.listErr
}

func (f *fakeProvider) ListManifests(_ context.Context, repo string) ([]core.Manifest, error) {
	if repo == f.failOn {
		return nil, errors.New("boom")
	}
	return []core.Manifest{{Digest: core.Digest("sha256:" + repo)}}, nil
}

func (f *fakeProvider) Delete(context.Context, string, core.Digest) (Outcome, error) {
	return NoOp, nil
}

func (f *fakeProvider) Untag(context.Context, string, string) (Outcome, error) { return NoOp, nil }

func names(inv core.Inventory) string {
	var out []string
	for _, r := range inv.Repositories {
		out = append(out, r.Name)
	}
	return strings.Join(out, ",")
}

func TestInventoryUsesCatalogSortedAndDeduplicated(t *testing.T) {
	p := &fakeProvider{catalog: []string{"b", "a", "b"}}
	inv, err := Inventory(context.Background(), &config.Registry{Name: "r"}, p, ListOptions{})
	if err != nil || names(inv) != "a,b" || inv.Registry != "r" || len(inv.Repositories[0].Manifests) != 1 {
		t.Fatalf("%+v %v", inv, err)
	}
}

func TestInventoryPrefersDiscoveryList(t *testing.T) {
	p := &fakeProvider{listErr: ErrNoCatalog}
	r := &config.Registry{Name: "r", Discovery: &config.Discovery{Repositories: []string{"z", "x"}}}
	inv, err := Inventory(context.Background(), r, p, ListOptions{Concurrency: 1})
	if err != nil || names(inv) != "x,z" {
		t.Fatalf("%+v %v", inv, err)
	}
}

func TestInventoryFailsClosed(t *testing.T) {
	if _, err := Inventory(context.Background(), &config.Registry{}, &fakeProvider{listErr: ErrNoCatalog}, ListOptions{}); !errors.Is(err, ErrNoCatalog) {
		t.Fatalf("catalog error: %v", err)
	}
	p := &fakeProvider{catalog: []string{"a", "b", "c"}, failOn: "b"}
	if _, err := Inventory(context.Background(), &config.Registry{}, p, ListOptions{}); err == nil || !strings.Contains(err.Error(), "repository b") {
		t.Fatalf("one failing repository fails the inventory: %v", err)
	}
}
