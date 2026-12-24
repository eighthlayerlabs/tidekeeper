package apply

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

const mtIndex = "application/vnd.oci.image.index.v1+json"

func item(digest string, d core.Decision, tags ...string) decision.Item {
	return decision.Item{Digest: core.Digest(digest), Decision: d, Tags: tags, MediaType: "application/vnd.oci.image.manifest.v1+json"}
}

func registry(items ...decision.Item) plan.Registry {
	return plan.Registry{
		Name: "main", Endpoint: "r.example.com", Status: plan.StatusOK, Apply: plan.Authorization{Authorized: true},
		Repositories: []plan.Repository{{RepoPlan: decision.RepoPlan{Name: "app", Items: items}}},
	}
}

func kinds(as []Action) string {
	var out []string
	for _, a := range as {
		out = append(out, a.Kind+":"+string(a.Digest))
	}
	return strings.Join(out, " ")
}

func outcomes(rs []Result) string {
	var out []string
	for _, r := range rs {
		out = append(out, string(r.Digest)+"="+string(r.Outcome))
	}
	return strings.Join(out, " ")
}

func TestSelectOrdersUntagsIndexesManifests(t *testing.T) {
	idx := item("sha256:i", core.DecisionDelete, "multi")
	idx.MediaType = mtIndex
	untag := item("sha256:u", core.DecisionUntag, "a", "b")
	untag.UntagTags = []string{"b"}
	actions, skipped := Select(registry(
		item("sha256:a", core.DecisionDelete), idx, untag,
		item("sha256:k", core.DecisionKeep), item("sha256:x", core.DecisionBlockedInUse),
	), nil)
	if kinds(actions) != "untag:sha256:u delete:sha256:i delete:sha256:a" || len(skipped) != 0 {
		t.Fatalf("%s / %v", kinds(actions), skipped)
	}
	if actions[0].Tags[0] != "b" || len(actions[0].Tags) != 1 {
		t.Fatalf("untag must carry only the tags to remove: %v", actions[0].Tags)
	}
}

func TestSelectIntersectsWithReviewedPlan(t *testing.T) {
	reviewed := registry(
		item("sha256:same", core.DecisionDelete, "v1"),
		item("sha256:nowused", core.DecisionDelete),
		item("sha256:retagged", core.DecisionDelete, "v2"),
		item("sha256:gone", core.DecisionDelete),
		item("sha256:kept", core.DecisionKeep),
	)
	fresh := registry(
		item("sha256:same", core.DecisionDelete, "v1"),
		item("sha256:nowused", core.DecisionBlockedInUse),
		item("sha256:retagged", core.DecisionDelete, "v2", "release-2"),
		item("sha256:kept", core.DecisionDelete), // the reviewer saw keep
		item("sha256:new", core.DecisionDelete),  // pushed after the review
	)
	actions, skipped := Select(fresh, &reviewed)
	if kinds(actions) != "delete:sha256:same" {
		t.Fatalf("only what both plans delete on the same state: %s", kinds(actions))
	}
	want := "sha256:gone=noop sha256:kept=skipped-not-reviewed sha256:new=skipped-not-reviewed sha256:nowused=skipped-changed sha256:retagged=skipped-changed"
	if got := outcomes(skipped); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// fakeTarget is an in-memory registry.
type fakeTarget struct {
	mu         sync.Mutex
	tags       map[string]core.Digest // tag -> digest
	deleted    []core.Digest
	untag      []string
	fail       map[core.Digest]error
	onCall     func(ctx context.Context)
	present    map[core.Digest]bool // manifests that exist until deleted
	existsErr  error
	resolveErr map[string]error // tag -> error from ResolveTag
}

func (f *fakeTarget) Delete(ctx context.Context, _ string, d core.Digest) (providers.Outcome, error) {
	if f.onCall != nil {
		f.onCall(ctx)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.fail[d]; err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	f.deleted = append(f.deleted, d)
	return providers.Deleted, nil
}

func (f *fakeTarget) Untag(_ context.Context, _, tag string) (providers.Outcome, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.tags[tag]; !ok {
		return providers.NoOp, nil
	}
	delete(f.tags, tag)
	f.untag = append(f.untag, tag)
	return providers.Untagged, nil
}

func (f *fakeTarget) ResolveTag(_ context.Context, _, tag string) (core.Digest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.resolveErr[tag]; err != nil {
		return "", err
	}
	d, ok := f.tags[tag]
	if !ok {
		return "", fmt.Errorf("tag %s: %w", tag, providers.ErrNotFound)
	}
	return d, nil
}

func (f *fakeTarget) ManifestExists(_ context.Context, _ string, d core.Digest) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.existsErr != nil {
		return false, f.existsErr
	}
	return f.present[d] && !slices.Contains(f.deleted, d), nil
}

// TestReferrersFollowTheirSubjects (ADR 0048): a referrer is deleted after
// its subject, and only once the subject is gone.
func TestReferrersFollowTheirSubjects(t *testing.T) {
	f := &fakeTarget{
		present: map[core.Digest]bool{"sha256:a": true, "sha256:b": true},
		fail:    map[core.Digest]error{"sha256:b": errors.New("503 service unavailable")},
	}
	actions := []Action{
		{Repository: "app", Digest: "sha256:sig-a", Kind: KindDelete, Subject: "sha256:a"},
		{Repository: "app", Digest: "sha256:sig-b", Kind: KindDelete, Subject: "sha256:b"},
		{Repository: "app", Digest: "sha256:a", Kind: KindDelete},
		{Repository: "app", Digest: "sha256:b", Kind: KindDelete},
	}
	sortActions(actions)
	ex := Execute(context.Background(), f, actions, Options{})
	want := "sha256:a=deleted sha256:b=failed sha256:sig-a=deleted sha256:sig-b=skipped-changed"
	if got := outcomes(ex.Results); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// A subject that cannot be checked fails the referrer's action.
	f = &fakeTarget{existsErr: errors.New("503 service unavailable")}
	ex = Execute(context.Background(), f, []Action{{Repository: "app", Digest: "sha256:sig", Kind: KindDelete, Subject: "sha256:x"}}, Options{})
	if got := outcomes(ex.Results); got != "sha256:sig=failed" || len(f.deleted) != 0 {
		t.Fatalf("unchecked subject: %s %v", got, f.deleted)
	}
}

func TestExecuteRevalidatesAndContinuesAfterErrors(t *testing.T) {
	f := &fakeTarget{
		tags: map[string]core.Digest{"v1": "sha256:a", "v2": "sha256:other", "dup": "sha256:u"},
		fail: map[core.Digest]error{"sha256:c": errors.New("503 service unavailable")},
	}
	actions := []Action{
		{Repository: "app", Digest: "sha256:u", Kind: KindUntag, Tags: []string{"dup"}},
		{Repository: "app", Digest: "sha256:a", Kind: KindDelete, Tags: []string{"v1"}},
		{Repository: "app", Digest: "sha256:b", Kind: KindDelete, Tags: []string{"v2"}},   // v2 moved
		{Repository: "app", Digest: "sha256:g", Kind: KindDelete, Tags: []string{"gone"}}, // tag removed
		{Repository: "app", Digest: "sha256:c", Kind: KindDelete},
		{Repository: "app", Digest: "sha256:d", Kind: KindDelete},
	}
	ex := Execute(context.Background(), f, actions, Options{})
	want := "sha256:u=untagged sha256:a=deleted sha256:b=skipped-changed sha256:g=skipped-changed sha256:c=failed sha256:d=deleted"
	if got := outcomes(ex.Results); got != want || ex.Stopped != nil || ex.Interrupted {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if fmt.Sprint(f.deleted) != "[sha256:a sha256:d]" {
		t.Fatalf("deleted %v", f.deleted)
	}
}

// TestRevalidationErrorsFail: a tag gone is a change (skipped), but a
// registry that cannot answer fails the action, and a denial stops the
// registry, so neither is reported as a success.
func TestRevalidationErrorsFail(t *testing.T) {
	f := &fakeTarget{
		tags: map[string]core.Digest{"v1": "sha256:a", "v2": "sha256:b", "v3": "sha256:c"},
		resolveErr: map[string]error{
			"v1": errors.New("503 service unavailable"),
			"v3": fmt.Errorf("resolve: %w", providers.ErrDenied),
		},
	}
	actions := []Action{
		{Repository: "app", Digest: "sha256:a", Kind: KindDelete, Tags: []string{"v1"}},
		{Repository: "app", Digest: "sha256:g", Kind: KindDelete, Tags: []string{"gone"}},
		{Repository: "app", Digest: "sha256:c", Kind: KindDelete, Tags: []string{"v3"}},
		{Repository: "app", Digest: "sha256:b", Kind: KindDelete, Tags: []string{"v2"}},
	}
	ex := Execute(context.Background(), f, actions, Options{})
	want := "sha256:a=failed sha256:g=skipped-changed sha256:c=failed sha256:b=not-run"
	if got := outcomes(ex.Results); got != want || ex.Stopped == nil || len(f.deleted) != 0 {
		t.Fatalf("got  %s (stopped %v, deleted %v)\nwant %s", got, ex.Stopped, f.deleted, want)
	}
}

func TestExecuteStopsAtFirstPermissionError(t *testing.T) {
	f := &fakeTarget{fail: map[core.Digest]error{"sha256:b": fmt.Errorf("delete: %w", providers.ErrDenied)}}
	actions := []Action{{Digest: "sha256:a", Kind: KindDelete}, {Digest: "sha256:b", Kind: KindDelete}, {Digest: "sha256:c", Kind: KindDelete}}
	ex := Execute(context.Background(), f, actions, Options{})
	if outcomes(ex.Results) != "sha256:a=deleted sha256:b=failed sha256:c=not-run" || ex.Stopped == nil {
		t.Fatalf("%s %v", outcomes(ex.Results), ex.Stopped)
	}
}

// TestSignalLetsTheInFlightRequestFinish: a signal during a deletion does
// not abort it, but no further action starts (ADR 0027).
func TestSignalLetsTheInFlightRequestFinish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeTarget{onCall: func(context.Context) { cancel() }}
	actions := []Action{{Digest: "sha256:a", Kind: KindDelete}, {Digest: "sha256:b", Kind: KindDelete}}
	ex := Execute(ctx, f, actions, Options{Grace: time.Minute})
	if outcomes(ex.Results) != "sha256:a=deleted sha256:b=not-run" || !ex.Interrupted {
		t.Fatalf("%s interrupted=%v", outcomes(ex.Results), ex.Interrupted)
	}
}

func TestSignalGraceExpires(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &fakeTarget{onCall: func(op context.Context) {
		cancel()
		<-op.Done() // a request that hangs past the grace period
	}}
	ex := Execute(ctx, f, []Action{{Digest: "sha256:a", Kind: KindDelete}}, Options{Grace: 10 * time.Millisecond})
	if outcomes(ex.Results) != "sha256:a=failed" {
		t.Fatalf("%s", outcomes(ex.Results))
	}
}

type fakeLock struct {
	busy, lose bool
	released   int
}

func (l *fakeLock) Acquire(ctx context.Context, _, _ string) (context.Context, func(), error) {
	if l.busy {
		return nil, nil, ErrLocked
	}
	if l.lose {
		held, cancel := context.WithCancelCause(ctx)
		cancel(ErrLockLost)
		return held, func() { l.released++ }, nil
	}
	return ctx, func() { l.released++ }, nil
}

func hashed(t *testing.T, p plan.Plan) plan.Plan {
	t.Helper()
	p.Mode, p.Provider, p.ConfigHash = "plan", "oci", "sha256:cfg"
	h, err := plan.Hash(p)
	if err != nil {
		t.Fatal(err)
	}
	p.PlanHash = h
	return p
}

func TestRunPerRegistryStatuses(t *testing.T) {
	ok := registry(item("sha256:a", core.DecisionDelete))
	unauth := registry(item("sha256:a", core.DecisionDelete))
	unauth.Name, unauth.Apply = "unauth", plan.Authorization{MissingKeys: []string{plan.KeyDeployment}}
	broken := plan.Registry{Name: "broken", Status: plan.StatusFailed, Reason: &core.Reason{Message: "listing failed"}}
	empty := registry(item("sha256:k", core.DecisionKeep))
	empty.Name = "empty"
	fresh := hashed(t, plan.Plan{Registries: []plan.Registry{ok, unauth, broken, empty}})
	f, lock := &fakeTarget{}, &fakeLock{}
	r := Run(context.Background(), RunOptions{Fresh: fresh, Open: func(string) (Target, error) { return f, nil }, Lock: lock, Concurrency: 2})
	var got []string
	for _, reg := range r.Registries {
		got = append(got, reg.Name+"="+reg.Status)
	}
	if strings.Join(got, " ") != "main=applied unauth=not-authorized broken=failed empty=nothing-to-do" || lock.released != 1 || len(f.deleted) != 1 {
		t.Fatalf("%v released=%d deleted=%v", got, lock.released, f.deleted)
	}
	if r.Registries[0].Counts[OutcomeDeleted] != 1 || r.Registries[1].Message != plan.KeyDeployment {
		t.Fatalf("%+v", r.Registries[:2])
	}
	busy := Run(context.Background(), RunOptions{Fresh: fresh, Open: func(string) (Target, error) { return f, nil }, Lock: &fakeLock{busy: true}})
	if busy.Registries[0].Status != StatusLocked || len(f.deleted) != 1 {
		t.Fatalf("locked registry must not be touched: %+v", busy.Registries[0])
	}
}

func TestLostLockStopsDeletions(t *testing.T) {
	fresh := hashed(t, plan.Plan{Registries: []plan.Registry{registry(item("sha256:a", core.DecisionDelete))}})
	f := &fakeTarget{}
	r := Run(context.Background(), RunOptions{Fresh: fresh, Open: func(string) (Target, error) { return f, nil }, Lock: &fakeLock{lose: true}})
	reg := r.Registries[0]
	if len(f.deleted) != 0 || reg.Status != StatusFailed || !strings.Contains(reg.Message, "lock lost") || r.Interrupted {
		t.Fatalf("deleted %v %+v", f.deleted, reg)
	}
}

func TestRunWithReviewedPlan(t *testing.T) {
	other := registry()
	other.Name = "other"
	reviewed := hashed(t, plan.Plan{Registries: []plan.Registry{registry(item("sha256:a", core.DecisionDelete))}})
	fresh := hashed(t, plan.Plan{Registries: []plan.Registry{registry(item("sha256:a", core.DecisionDelete), item("sha256:b", core.DecisionDelete)), other}})
	f := &fakeTarget{}
	r := Run(context.Background(), RunOptions{Fresh: fresh, Reviewed: &reviewed, Open: func(string) (Target, error) { return f, nil }, Lock: &fakeLock{}})
	if fmt.Sprint(f.deleted) != "[sha256:a]" || r.ReviewedPlanHash != reviewed.PlanHash || r.Registries[1].Status != StatusFailed {
		t.Fatalf("deleted %v %+v", f.deleted, r.Registries)
	}
}

func TestCheckReviewed(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	fresh := hashed(t, plan.Plan{ReferenceTime: now})
	mk := func(mut func(*plan.Plan)) plan.Plan {
		p := plan.Plan{ReferenceTime: now.Add(-time.Hour)}
		p = hashed(t, p)
		mut(&p)
		return p
	}
	rehash := func(p *plan.Plan) { p.PlanHash, _ = plan.Hash(*p) }
	tests := map[string]struct {
		p    plan.Plan
		want string
	}{
		"ok":         {mk(func(*plan.Plan) {}), ""},
		"tampered":   {mk(func(p *plan.Plan) { p.Registries = []plan.Registry{{Name: "x"}} }), "modified"},
		"not a plan": {mk(func(p *plan.Plan) { p.Mode = "apply"; rehash(p) }), "mode"},
		"provider":   {mk(func(p *plan.Plan) { p.Provider = "acr"; rehash(p) }), "provider"},
		"config":     {mk(func(p *plan.Plan) { p.ConfigHash = "sha256:other"; rehash(p) }), "different configuration"},
		"too old":    {mk(func(p *plan.Plan) { p.ReferenceTime = now.Add(-25 * time.Hour); rehash(p) }), "old"},
		"future":     {mk(func(p *plan.Plan) { p.ReferenceTime = now.Add(time.Hour); rehash(p) }), "future"},
	}
	for name, tt := range tests {
		err := CheckReviewed(tt.p, fresh, DefaultPlanMaxAge)
		if (tt.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestSelectNeverExceedsEitherPlan (property): whatever the two plans say,
// an action is only taken when both plans take it on the same tags, and
// every fresh action is either taken or reported.
func TestSelectNeverExceedsEitherPlan(t *testing.T) {
	decisions := []core.Decision{core.DecisionDelete, core.DecisionUntag, core.DecisionKeep, core.DecisionBlockedInUse, core.DecisionUnknownUsage}
	tagSets := [][]string{nil, {"a"}, {"a", "b"}}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		var fItems, rItems []decision.Item
		for i := range 6 {
			dg := fmt.Sprintf("sha256:%d", i)
			if rnd.IntN(5) > 0 {
				it := item(dg, decisions[rnd.IntN(len(decisions))], tagSets[rnd.IntN(3)]...)
				it.UntagTags = it.Tags
				fItems = append(fItems, it)
			}
			if rnd.IntN(5) > 0 {
				it := item(dg, decisions[rnd.IntN(len(decisions))], tagSets[rnd.IntN(3)]...)
				it.UntagTags = it.Tags
				rItems = append(rItems, it)
			}
		}
		fresh, reviewed := registry(fItems...), registry(rItems...)
		actions, skipped := Select(fresh, &reviewed)
		fm, rm := items(fresh), items(reviewed)
		for _, a := range actions {
			f, r := fm[key{a.Repository, a.Digest}], rm[key{a.Repository, a.Digest}]
			if f.Decision != r.Decision || !f.Decision.Removes() || fmt.Sprint(sorted(f.Tags)) != fmt.Sprint(sorted(r.Tags)) {
				t.Fatalf("action %+v beyond the plans: fresh %+v reviewed %+v", a, f, r)
			}
		}
		reported := map[core.Digest]bool{}
		for _, a := range actions {
			reported[a.Digest] = true
		}
		for _, s := range skipped {
			reported[s.Digest] = true
		}
		for k, it := range fm {
			if _, ok := actionOf(k, it); ok && !reported[k.digest] {
				t.Fatalf("fresh action on %s neither taken nor reported", k.digest)
			}
		}
	}
}

// FuzzCheckReviewed: a plan file is user input: verifying it never panics,
// and a file whose content does not match its hash is always rejected.
func FuzzCheckReviewed(f *testing.F) {
	fresh := plan.Plan{Mode: "plan", Provider: "oci", ConfigHash: "sha256:c", ReferenceTime: time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)}
	good := fresh
	good.ReferenceTime = fresh.ReferenceTime.Add(-time.Hour)
	good.PlanHash, _ = plan.Hash(good)
	b, _ := json.Marshal(good)
	f.Add(b)
	f.Add([]byte(`{"mode":"plan","provider":"oci","planHash":"sha256:x"}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		var reviewed plan.Plan
		if json.Unmarshal(raw, &reviewed) != nil {
			return
		}
		err := CheckReviewed(reviewed, fresh, 24*time.Hour)
		if h, herr := plan.Hash(reviewed); herr == nil && h != reviewed.PlanHash && err == nil {
			t.Fatalf("a plan whose hash does not match was accepted: %s", raw)
		}
	})
}
