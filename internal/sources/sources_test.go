package sources

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func writeSnapshot(t *testing.T, dir string, collected time.Time) string {
	t.Helper()
	p := filepath.Join(dir, "usage.json")
	body := `{"version":1,"source":"prod","collectedAt":"` + collected.Format(time.RFC3339) + `","complete":true,"references":[{"registry":"r.example.com","repository":"app","digest":"sha256:a","workload":{"cluster":"prod","kind":"Pod","name":"x"}}]}`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return "usage.json"
}

func TestFileSourceFreshAndStale(t *testing.T) {
	dir := t.TempDir()
	file := writeSnapshot(t, dir, now.Add(-2*time.Hour))
	l := Loader{File: &config.File{}, BaseDir: dir, Now: now}
	fresh := l.ForRegistry(&config.Registry{UsageSources: []config.UsageSourceRef{{Snapshot: &config.SnapshotSource{File: file, MaxAge: "3h"}}}})
	if len(fresh.Notes) != 0 || len(fresh.Index.Incomplete()) != 0 || len(fresh.Index.Uses("r.example.com", "app", "sha256:a")) != 1 {
		t.Fatalf("fresh: %+v", fresh)
	}
	stale := l.ForRegistry(&config.Registry{UsageSources: []config.UsageSourceRef{{Snapshot: &config.SnapshotSource{File: file, MaxAge: "1h"}}}})
	if len(stale.Index.Incomplete()) != 1 || !strings.Contains(stale.Notes[0], "maxAge") {
		t.Fatalf("stale must fail closed: %+v", stale)
	}
	def := l.ForRegistry(&config.Registry{UsageSources: []config.UsageSourceRef{{Snapshot: &config.SnapshotSource{File: file}}}})
	if len(def.Index.Incomplete()) != 1 {
		t.Fatal("2h old exceeds the 1h default (ADR 0038)")
	}
}

func TestUnavailableSourcesFailClosed(t *testing.T) {
	f := &config.File{ExternalUsageSources: []config.ExternalSource{{Name: "vms", SnapshotSource: config.SnapshotSource{HTTPS: "https://x.example.com/u.json"}}}}
	l := Loader{File: f, BaseDir: t.TempDir(), Now: now}
	for name, src := range map[string]config.UsageSourceRef{
		"missing file": {Snapshot: &config.SnapshotSource{File: "nope.json"}},
		"kubernetes":   {Kubernetes: &config.KubernetesSource{Clusters: []string{"a"}}},
		"https":        {External: "vms"},
		"undeclared":   {External: "ghost"},
	} {
		res := l.ForRegistry(&config.Registry{UsageSources: []config.UsageSourceRef{src}})
		if len(res.Index.Incomplete()) != 1 || len(res.Notes) != 1 {
			t.Errorf("%s: must be incomplete with a note: %+v", name, res)
		}
	}
}

func TestExtraSnapshotsApplyToEveryRegistry(t *testing.T) {
	extra := usage.Snapshot{Version: 1, Source: "cli", Complete: true, References: []usage.Use{{Registry: "r.example.com", Repository: "app", Digest: "sha256:b"}}}
	res := Loader{File: &config.File{}, Now: now, Extra: []usage.Snapshot{extra}}.ForRegistry(&config.Registry{})
	if len(res.Index.Uses("r.example.com", "app", "sha256:b")) != 1 {
		t.Fatal("extra snapshot must be indexed")
	}
}

func TestRemoteSources(t *testing.T) {
	snap := func(age time.Duration) usage.Snapshot {
		return usage.Snapshot{
			Version: 1, Source: "prod", Complete: true, CollectedAt: now.Add(-age),
			References: []usage.Use{{Registry: "r.example.com", Repository: "app", Digest: "sha256:c"}},
		}
	}
	ok := func(age time.Duration) func(string) (usage.Snapshot, error) {
		return func(string) (usage.Snapshot, error) { return snap(age), nil }
	}
	failing := func(string) (usage.Snapshot, error) { return usage.Snapshot{}, errors.New("unauthorized") }
	oci := config.UsageSourceRef{Snapshot: &config.SnapshotSource{OCI: "r.example.com/usage/snapshots:prod"}}
	https := config.UsageSourceRef{Snapshot: &config.SnapshotSource{HTTPS: "https://x.example.com/u.json", MaxAge: "10m"}}
	tests := []struct {
		name     string
		l        Loader
		src      config.UsageSourceRef
		complete bool
	}{
		{"oci fresh", Loader{FetchOCI: ok(5 * time.Minute)}, oci, true},
		{"oci stale", Loader{FetchOCI: ok(2 * time.Hour)}, oci, false},
		{"oci error", Loader{FetchOCI: failing}, oci, false},
		{"oci offline", Loader{}, oci, false},
		{"https fresh", Loader{FetchHTTPS: ok(time.Minute)}, https, true},
		{"https stale", Loader{FetchHTTPS: ok(11 * time.Minute)}, https, false},
		{
			"kubernetes collect error",
			Loader{Collect: func(string) (usage.Snapshot, error) { return usage.Snapshot{}, errors.New("403") }},
			config.UsageSourceRef{Kubernetes: &config.KubernetesSource{Clusters: []string{"a"}}},
			false,
		},
	}
	for _, tt := range tests {
		tt.l.File, tt.l.Now = &config.File{}, now
		res := tt.l.ForRegistry(&config.Registry{UsageSources: []config.UsageSourceRef{tt.src}})
		if (len(res.Index.Incomplete()) == 0) != tt.complete || (len(res.Notes) == 0) != tt.complete {
			t.Errorf("%s: incomplete=%v notes=%v", tt.name, res.Index.Incomplete(), res.Notes)
		}
		if tt.complete && len(res.Index.Uses("r.example.com", "app", "sha256:c")) != 1 {
			t.Errorf("%s: usage not indexed", tt.name)
		}
	}
}

func TestFutureSnapshotIsUnusable(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	s := usage.Snapshot{Source: "prod", CollectedAt: now.Add(time.Hour)}
	if note := stale(s, "", now); !strings.Contains(note, "in the future") {
		t.Errorf("a snapshot from the future: %q", note)
	}
	s.CollectedAt = now.Add(2 * time.Minute)
	if note := stale(s, "", now); note != "" {
		t.Errorf("small clock skew is tolerated: %q", note)
	}
}
