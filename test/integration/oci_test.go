//go:build integration

// Integration tests against a real distribution/distribution registry
// (registry:3, deletes enabled) started by `make registry-up`. Run with
// `make test-integration`. Every run uses fresh repository names, so the
// registry can be reused between runs.
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/clock"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/test/integration/seed"
)

var (
	endpoint = envOr("TK_REGISTRY", "localhost:5000")
	runID    = fmt.Sprintf("it%d", time.Now().UnixNano())
	repoSeq  atomic.Int64
	refTime  = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	amd64    = seed.Platform{OS: "linux", Arch: "amd64"}
	arm64    = seed.Platform{OS: "linux", Arch: "arm64"}
)

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+endpoint+"/v2/", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintf(os.Stderr, "no registry at %s (%v): run 'make registry-up' first\n", endpoint, err)
		os.Exit(1)
	}
	_ = resp.Body.Close()
	os.Exit(m.Run())
}

func daysAgo(n int) time.Time { return refTime.Add(-time.Duration(n) * 24 * time.Hour) }

// repoName is unique per call, so repeated runs (-count) never share state.
func repoName(t *testing.T, suffix string) string {
	n := repoSeq.Add(1)
	return fmt.Sprintf("%s/%s-%s-%d", runID, strings.ToLower(strings.ReplaceAll(t.Name(), "/", "-")), suffix, n)
}

func adapter(t *testing.T) *oci.Adapter {
	t.Helper()
	a, err := oci.New(oci.Options{Endpoint: endpoint, PlainHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// must returns a function that unwraps (value, error) or fails the test:
// must[T](t)(f()).
func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func byTag(ms []core.Manifest) map[string]core.Manifest {
	out := map[string]core.Manifest{}
	for _, m := range ms {
		for _, tg := range m.Tags {
			out[tg.Name] = m
		}
	}
	return out
}

func digests(ms []core.Manifest) []core.Digest {
	var out []core.Digest
	for _, m := range ms {
		out = append(out, m.Digest)
	}
	return out
}

func TestListing(t *testing.T) {
	ctx := context.Background()
	pushed := must[ocispec.Descriptor](t)
	p, repo := seed.Pusher{Endpoint: endpoint}, repoName(t, "app")
	img := pushed(p.Image(ctx, repo, daysAgo(10), amd64, "a", "v1", "stable"))
	undated := pushed(p.Image(ctx, repo, time.Time{}, amd64, "b", "nodate"))
	c1 := pushed(p.Image(ctx, repo, daysAgo(5), amd64, "c1"))
	c2 := pushed(p.Image(ctx, repo, daysAgo(3), arm64, "c2"))
	idx := pushed(p.Index(ctx, repo, []ocispec.Descriptor{c1, c2}, []seed.Platform{amd64, arm64}, "multi"))
	pushed(p.Referrer(ctx, repo, img, "application/vnd.example.signature"))

	// Without the referrers API (registry:3), oras-go must have created the
	// tag-schema tag, otherwise the exclusion checked below is vacuous; with
	// it (Zot), there is no such tag.
	if raw := rawTags(t, repo); strings.Contains(raw, `"sha256-`) == hasReferrersAPI(t, repo, img) {
		t.Fatalf("referrers API %v, but tags %s", hasReferrersAPI(t, repo, img), raw)
	}
	a := adapter(t)
	repos := must[[]string](t)(a.ListRepositories(ctx))
	if !slices.Contains(repos, repo) {
		t.Fatalf("catalog misses %s", repo)
	}
	ms := must[[]core.Manifest](t)(a.ListManifests(ctx, repo))
	tags := byTag(ms)
	if len(ms) != 5 {
		t.Fatalf("want image, undated, index and 2 children (no referrers): %v", digests(ms))
	}
	if m := tags["v1"]; m.Digest != core.Digest(img.Digest) || strings.Join(m.TagNames(), ",") != "stable,v1" || !m.Created.Equal(daysAgo(10)) || m.Platform != "linux/amd64" {
		t.Fatalf("image: %+v", m)
	}
	if !tags["nodate"].Created.IsZero() || tags["nodate"].Digest != core.Digest(undated.Digest) {
		t.Fatalf("undated: %+v", tags["nodate"])
	}
	i := tags["multi"]
	if i.Digest != core.Digest(idx.Digest) || len(i.Children) != 2 || !i.SizeIsBound || !i.Created.Equal(daysAgo(3)) {
		t.Fatalf("index: %+v", i)
	}
	for _, m := range ms {
		if m.IsUntagged() && m.Platform == "" {
			t.Fatalf("index child without platform: %+v", m)
		}
		for _, tg := range m.Tags {
			if strings.HasPrefix(tg.Name, "sha256-") {
				t.Fatalf("referrers tag schema listed: %s", tg.Name)
			}
		}
	}
}

// hasReferrersAPI reports whether the registry answers the referrers API
// for subject (Zot does, registry:3 does not).
func hasReferrersAPI(t *testing.T, repo string, subject ocispec.Descriptor) bool {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+endpoint+"/v2/"+repo+"/referrers/"+subject.Digest.String(), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// rawTags returns the registry's tags/list response body.
func rawTags(t *testing.T, repo string) string {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+endpoint+"/v2/"+repo+"/tags/list", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var b bytes.Buffer
	_, _ = b.ReadFrom(resp.Body)
	return b.String()
}

// TestRetaggedManifestBecomesInvisible documents a limit of the OCI API:
// a manifest that loses its last tag and is not in an index cannot be listed,
// so tidekeeper never plans it (docs/providers/oci.md §3).
func TestRetaggedManifestBecomesInvisible(t *testing.T) {
	ctx := context.Background()
	pushed := must[ocispec.Descriptor](t)
	p, repo := seed.Pusher{Endpoint: endpoint}, repoName(t, "app")
	old := pushed(p.Image(ctx, repo, daysAgo(9), amd64, "old", "latest"))
	newer := pushed(p.Image(ctx, repo, daysAgo(1), amd64, "new", "latest"))
	ms := must[[]core.Manifest](t)(adapter(t).ListManifests(ctx, repo))
	if len(ms) != 1 || ms[0].Digest != core.Digest(newer.Digest) {
		t.Fatalf("only the tagged manifest is visible, got %v (old %s)", digests(ms), old.Digest)
	}
}

// TestUntaggedRootsAreWalked: digests known from a provider API (GHCR's
// untagged versions) are walked like tags, so an untagged index keeps its
// children visible; a root that does not exist is skipped.
func TestUntaggedRootsAreWalked(t *testing.T) {
	ctx := context.Background()
	pushed := must[ocispec.Descriptor](t)
	p, repo := seed.Pusher{Endpoint: endpoint}, repoName(t, "app")
	tagged := pushed(p.Image(ctx, repo, daysAgo(4), amd64, "t", "v1"))
	c1 := pushed(p.Image(ctx, repo, daysAgo(5), amd64, "u1"))
	c2 := pushed(p.Image(ctx, repo, daysAgo(5), arm64, "u2"))
	idx := pushed(p.Index(ctx, repo, []ocispec.Descriptor{c1, c2}, []seed.Platform{amd64, arm64}))
	roots := []core.Digest{core.Digest(idx.Digest), core.Digest(tagged.Digest), core.Digest("sha256:" + strings.Repeat("0", 64))}
	ms := must[[]core.Manifest](t)(adapter(t).ListManifestsFrom(ctx, repo, roots))
	if len(ms) != 4 {
		t.Fatalf("want the tagged image, the untagged index and its 2 children: %v", digests(ms))
	}
	for _, m := range ms {
		if m.Digest == core.Digest(idx.Digest) && (len(m.Children) != 2 || !m.IsUntagged()) {
			t.Fatalf("untagged index: %+v", m)
		}
	}
}

func TestDeleteAndUntagAgainstRegistry(t *testing.T) {
	ctx := context.Background()
	pushed := must[ocispec.Descriptor](t)
	p, repo := seed.Pusher{Endpoint: endpoint}, repoName(t, "app")
	img := pushed(p.Image(ctx, repo, daysAgo(10), amd64, "x", "v1", "v2"))
	c1 := pushed(p.Image(ctx, repo, daysAgo(5), amd64, "c1"))
	idx := pushed(p.Index(ctx, repo, []ocispec.Descriptor{c1}, []seed.Platform{amd64}, "multi"))
	a := adapter(t)
	expect := func(o providers.Outcome, err error, want providers.Outcome) {
		t.Helper()
		if err != nil || o != want {
			t.Fatalf("got %v %v, want %v", o, err, want)
		}
	}

	o, err := a.Untag(ctx, repo, "v2")
	expect(o, err, providers.Untagged)
	o, err = a.Untag(ctx, repo, "v2")
	expect(o, err, providers.NoOp)
	if m := byTag(must[[]core.Manifest](t)(a.ListManifests(ctx, repo)))["v1"]; m.Digest != core.Digest(img.Digest) || len(m.Tags) != 1 {
		t.Fatalf("untag keeps the manifest and its other tags: %+v", m)
	}

	o, err = a.Delete(ctx, repo, core.Digest(img.Digest))
	expect(o, err, providers.Deleted)
	o, err = a.Delete(ctx, repo, core.Digest(img.Digest))
	expect(o, err, providers.NoOp)

	// Deleting an index does not cascade: the child stays fetchable by digest.
	o, err = a.Delete(ctx, repo, core.Digest(idx.Digest))
	expect(o, err, providers.Deleted)
	o, err = a.Delete(ctx, repo, core.Digest(c1.Digest))
	expect(o, err, providers.Deleted)
	if ms := must[[]core.Manifest](t)(a.ListManifests(ctx, repo)); len(ms) != 0 {
		t.Fatalf("repository should be empty: %v", digests(ms))
	}
	if _, err := a.ListManifests(ctx, runID+"/does-not-exist"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Fatalf("unknown repository: %v", err)
	}
}

// seedPlanRepo pushes the plan scenario and returns digests by name.
func seedPlanRepo(t *testing.T, repo string) map[string]core.Digest {
	ctx := context.Background()
	p := seed.Pusher{Endpoint: endpoint}
	d := map[string]core.Digest{}
	pushed := must[ocispec.Descriptor](t)
	add := func(name string, desc ocispec.Descriptor) ocispec.Descriptor {
		d[name] = core.Digest(desc.Digest)
		return desc
	}
	add("old", pushed(p.Image(ctx, repo, daysAgo(90), amd64, "old", "v1")))
	add("inuse", pushed(p.Image(ctx, repo, daysAgo(60), amd64, "inuse", "v2")))
	add("release", pushed(p.Image(ctx, repo, daysAgo(100), amd64, "release", "release-1")))
	add("recent", pushed(p.Image(ctx, repo, daysAgo(2), amd64, "recent", "v4")))
	add("undated", pushed(p.Image(ctx, repo, time.Time{}, amd64, "undated", "nodate")))
	oa := add("oldchild-a", pushed(p.Image(ctx, repo, daysAgo(80), amd64, "oa")))
	ob := add("oldchild-b", pushed(p.Image(ctx, repo, daysAgo(80), arm64, "ob")))
	add("oldindex", pushed(p.Index(ctx, repo, []ocispec.Descriptor{oa, ob}, []seed.Platform{amd64, arm64}, "multi-old")))
	ka := add("keptchild", pushed(p.Image(ctx, repo, daysAgo(70), amd64, "ka")))
	add("keptindex", pushed(p.Index(ctx, repo, []ocispec.Descriptor{ka}, []seed.Platform{amd64}, "release-multi")))
	return d
}

func writePlanConfig(t *testing.T, repo string, inUse core.Digest) string {
	dir := t.TempDir()
	snap := fmt.Sprintf(`{"version":1,"source":"it","collectedAt":%q,"complete":true,"references":[
		{"registry":%q,"repository":%q,"digest":%q,"workload":{"cluster":"kind","namespace":"default","kind":"Deployment","name":"web","container":"app"}}]}`,
		refTime.Format(time.RFC3339), endpoint, repo, inUse)
	cfg := fmt.Sprintf(`version: 1
provider: oci
defaults:
  safeguards: {minKeep: 1, minAge: 1d, maxDeletePercent: 100}
registries:
  - name: local
    endpoint: %s
    authRef: {authType: anonymous, allowDiscouragedAuth: {reason: integration tests}}
    transport: {plainHTTP: {reason: local registry without TLS}}
    discovery: {repositories: [%s]}
    usageSources: [{snapshot: {file: usage.json, maxAge: 30d}}]
    rules:
      - id: old
        delete: {olderThanDays: 30}
      - id: releases
        keep: {tagPrefix: release-}
`, endpoint, repo)
	for name, content := range map[string]string{"usage.json": snap, "config.yaml": cfg} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "config.yaml")
}

func runPlan(t *testing.T, cfg string) (plan.Plan, string) {
	t.Helper()
	var out, errb bytes.Buffer
	b := cli.Binary{Name: "tidekeeper-oci", Providers: []string{"oci"}, Adapters: map[string]providers.Factory{"oci": oci.Factory}}
	rt := cli.Runtime{Stdout: &out, Stderr: &errb, LookupEnv: os.LookupEnv, Clock: clock.Fixed(refTime)}
	if code := cli.RunWith(b, []string{"plan", "--config", cfg, "--reference-time", refTime.Format(time.RFC3339)}, rt); code != cli.ExitOK {
		t.Fatalf("plan exit %d:\n%s", code, errb.String())
	}
	var p plan.Plan
	if err := json.Unmarshal(out.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p, out.String()
}

func planDecisions(p plan.Plan) map[core.Digest]core.Decision {
	out := map[core.Digest]core.Decision{}
	for _, r := range p.Registries {
		for _, repo := range r.Repositories {
			for _, it := range repo.Items {
				out[it.Digest] = it.Decision
			}
		}
	}
	return out
}

// TestPlanThenAdapterDelete: live plan, determinism, deletion of the planned
// digests through the adapter and an idempotent second pass (apply_test.go
// covers the real apply).
func TestPlanThenAdapterDelete(t *testing.T) {
	ctx := context.Background()
	repo := repoName(t, "web")
	d := seedPlanRepo(t, repo)
	cfg := writePlanConfig(t, repo, d["inuse"])

	p, first := runPlan(t, cfg)
	if _, second := runPlan(t, cfg); first != second {
		t.Fatal("two plans of the same registry state differ")
	}
	got := planDecisions(p)
	want := map[string]core.Decision{
		"old": core.DecisionDelete, "inuse": core.DecisionBlockedInUse, "release": core.DecisionKeep,
		"recent": core.DecisionKeep, "undated": core.DecisionKeep, "oldindex": core.DecisionDelete,
		"oldchild-a": core.DecisionDelete, "oldchild-b": core.DecisionDelete,
		"keptindex": core.DecisionKeep, "keptchild": core.DecisionProtected,
	}
	for name, dec := range want {
		if got[d[name]] != dec {
			t.Errorf("%s: got %s, want %s", name, got[d[name]], dec)
		}
	}
	if t.Failed() {
		t.Fatalf("plan:\n%s", first)
	}

	// In apply's order: an index before its children (Zot refuses to delete
	// a manifest an index still references, with 405 DENIED).
	var deletes []core.Digest
	for _, name := range []string{"oldindex", "old", "oldchild-a", "oldchild-b"} {
		deletes = append(deletes, d[name])
	}
	a := adapter(t)
	for pass, wantOutcome := range []providers.Outcome{providers.Deleted, providers.NoOp} {
		for _, dg := range deletes {
			if o, err := a.Delete(ctx, repo, dg); err != nil || o != wantOutcome {
				t.Fatalf("pass %d delete %s: %v %v", pass, dg, o, err)
			}
		}
	}
	afterPlan, _ := runPlan(t, cfg)
	after := planDecisions(afterPlan)
	for _, name := range []string{"old", "oldindex", "oldchild-a", "oldchild-b"} {
		if _, still := after[d[name]]; still {
			t.Errorf("%s still listed after delete", name)
		}
	}
	for _, name := range []string{"inuse", "release", "recent", "undated", "keptindex", "keptchild"} {
		if _, ok := after[d[name]]; !ok {
			t.Errorf("%s must survive", name)
		}
	}
}

func runCLI(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	b := cli.Binary{Name: "tidekeeper-oci", Providers: []string{"oci"}, Adapters: map[string]providers.Factory{"oci": oci.Factory}}
	rt := cli.Runtime{Stdout: &out, Stderr: &errb, LookupEnv: os.LookupEnv, Clock: clock.Real{}}
	code := cli.RunWith(b, args, rt)
	return out.String(), errb.String(), code
}

// TestPreflightAgainstRegistry: phase 6 passes against registry:3 (with the
// expected warnings: plain HTTP, delete permission not verifiable without a
// token flow) and fails, blocking apply, for a missing repository.
func TestPreflightAgainstRegistry(t *testing.T) {
	ctx := context.Background()
	repo := repoName(t, "web")
	if _, err := (seed.Pusher{Endpoint: endpoint}).Image(ctx, repo, daysAgo(1), amd64, "x", "v1"); err != nil {
		t.Fatal(err)
	}
	cfg := writePlanConfig(t, repo, core.Digest("sha256:"+strings.Repeat("0", 64)))
	out, stderr, code := runCLI(t, "preflight", "--config", cfg)
	if code != cli.ExitOK || !strings.Contains(out, `"number":6`) || !strings.Contains(out, `"status":"warn"`) {
		t.Fatalf("exit %d\n%s\n%s", code, out, stderr)
	}
	for _, want := range []string{`"status":"ok","code":"dns"`, `"status":"warn","code":"delete-permission"`, "1 of 1 declared repositories exist"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}

	missing := writePlanConfig(t, repo+"-missing", core.Digest("sha256:"+strings.Repeat("0", 64)))
	out, _, code = runCLI(t, "preflight", "--config", missing)
	if code != 60 || !strings.Contains(out, "does not exist") {
		t.Fatalf("missing repository: exit %d\n%s", code, out)
	}
	out, _, _ = runCLI(t, "plan", "--config", missing, "--apply")
	var p plan.Plan
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatal(err)
	}
	if p.Registries[0].Apply.Authorized || len(p.Registries[0].Apply.BlockedBy) == 0 {
		t.Fatalf("a failed preflight must block apply: %+v", p.Registries[0].Apply)
	}
}

// TestOrphanReferrersAgainstRegistry (ADR 0047, 0048): a cosign
// tag-scheme signature whose image was deleted is selected by
// orphanReferrers, and so is the signature of an image this plan deletes;
// the signature of a kept image is not, and an age rule reaches none.
func TestOrphanReferrersAgainstRegistry(t *testing.T) {
	ctx := context.Background()
	pushed := must[ocispec.Descriptor](t)
	p, repo := seed.Pusher{Endpoint: endpoint}, repoName(t, "app")
	live := pushed(p.Image(ctx, repo, daysAgo(2), amd64, "live", "v2"))
	old := pushed(p.Image(ctx, repo, daysAgo(200), amd64, "old", "v1"))
	gone := pushed(p.Image(ctx, repo, daysAgo(200), amd64, "gone", "v0"))
	sigTag := func(d ocispec.Descriptor) string {
		return "sha256-" + strings.TrimPrefix(d.Digest.String(), "sha256:") + ".sig"
	}
	liveSig := pushed(p.Image(ctx, repo, daysAgo(200), amd64, "sig-live", sigTag(live)))
	oldSig := pushed(p.Image(ctx, repo, daysAgo(200), amd64, "sig-old", sigTag(old)))
	goneSig := pushed(p.Image(ctx, repo, daysAgo(200), amd64, "sig-gone", sigTag(gone)))
	a := adapter(t)
	if _, err := a.Delete(ctx, repo, core.Digest(gone.Digest)); err != nil {
		t.Fatal(err)
	}
	ms := must[[]core.Manifest](t)(a.ListManifests(ctx, repo))
	rs, err := policy.Compile([]policy.RuleSpec{
		{ID: "old", Delete: &policy.SelectorSpec{OlderThanDays: ptrTo(30)}},
		{ID: "orphans", Delete: &policy.SelectorSpec{OrphanReferrers: true}},
	}, "rules")
	if err != nil {
		t.Fatal(err)
	}
	p0 := decision.DecideRepository(decision.Input{
		Registry: endpoint, Repository: repo, Manifests: ms, Now: refTime,
		Settings: decision.Settings{Rules: rs, Safeguards: decision.Safeguards{MaxDeletePercent: 100}},
	})
	got := map[core.Digest]decision.Item{}
	for _, it := range p0.Items {
		got[it.Digest] = it
	}
	if it := got[core.Digest(goneSig.Digest)]; it.Decision != core.DecisionDelete || it.Reason.Ref != "orphans" {
		t.Errorf("the orphaned signature is deleted: %+v", it)
	}
	if it := got[core.Digest(old.Digest)]; it.Decision != core.DecisionDelete {
		t.Errorf("the 200-day-old image is old: %+v", it)
	}
	if it := got[core.Digest(oldSig.Digest)]; it.Decision != core.DecisionDelete || it.Reason.Ref != "orphans" {
		t.Errorf("the signature of an image this plan deletes goes with it: %+v", it)
	}
	if it := got[core.Digest(liveSig.Digest)]; it.Decision != core.DecisionProtected {
		t.Errorf("the kept image's 200-day-old signature stays: %+v", it)
	}
}

func ptrTo[T any](v T) *T { return &v }
