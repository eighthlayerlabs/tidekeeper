package lock

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
)

// fakeAPI stores Leases with optimistic concurrency like the API server.
type fakeAPI struct {
	mu        sync.Mutex
	objs      map[string]leaseObject
	rv        int
	failWrite error
}

func newFakeAPI() *fakeAPI { return &fakeAPI{objs: map[string]leaseObject{}} }

func roundTrip(in, out any) {
	b, _ := json.Marshal(in)
	_ = json.Unmarshal(b, out)
}

func (f *fakeAPI) Get(_ context.Context, path string, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.objs[path]
	if !ok {
		return &kube.StatusError{Code: http.StatusNotFound}
	}
	roundTrip(o, out)
	return nil
}

func (f *fakeAPI) Create(_ context.Context, path string, obj, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	var o leaseObject
	roundTrip(obj, &o)
	key := path + "/" + o.Metadata.Name
	if _, ok := f.objs[key]; ok {
		return &kube.StatusError{Code: http.StatusConflict}
	}
	f.rv++
	o.Metadata.ResourceVersion = strconv.Itoa(f.rv)
	f.objs[key] = o
	roundTrip(o, out)
	return nil
}

func (f *fakeAPI) Update(_ context.Context, path string, obj, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failWrite != nil {
		return f.failWrite
	}
	var o leaseObject
	roundTrip(obj, &o)
	if cur, ok := f.objs[path]; !ok || cur.Metadata.ResourceVersion != o.Metadata.ResourceVersion {
		return &kube.StatusError{Code: http.StatusConflict}
	}
	f.rv++
	o.Metadata.ResourceVersion = strconv.Itoa(f.rv)
	f.objs[path] = o
	roundTrip(o, out)
	return nil
}

// steal makes another holder take the lease (as after a renewal gap).
func (f *fakeAPI) steal(holder string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, o := range f.objs {
		o.Spec.HolderIdentity = holder
		f.rv++
		o.Metadata.ResourceVersion = strconv.Itoa(f.rv)
		f.objs[k] = o
	}
}

func (f *fakeAPI) only() leaseObject {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, o := range f.objs {
		return o
	}
	return leaseObject{}
}

func lease(api API, holder, cfg string, now func() time.Time) Lease {
	return Lease{API: api, Namespace: "tk", Holder: holder, ConfigHash: cfg, Version: "test", Now: now, RenewEvery: time.Hour}
}

func TestLeaseExclusionAndRelease(t *testing.T) {
	api := newFakeAPI()
	ctx := context.Background()
	_, release, err := lease(api, "pod-a/1", "sha256:c", nil).Acquire(ctx, "oci", "r.example.com")
	if err != nil {
		t.Fatal(err)
	}
	o := api.only()
	if o.Spec.HolderIdentity != "pod-a/1" || o.Spec.LeaseDurationSeconds != 60 || o.Metadata.Name != Name("oci", "r.example.com") || o.Metadata.Annotations[annotationConfig] != "sha256:c" {
		t.Fatalf("%+v", o)
	}
	if _, _, err := lease(api, "pod-b/2", "sha256:c", nil).Acquire(ctx, "oci", "r.example.com"); !errors.Is(err, apply.ErrLocked) || !strings.Contains(err.Error(), "pod-a/1") {
		t.Fatalf("a live lease must block: %v", err)
	}
	release()
	release() // idempotent
	if h := api.only().Spec.HolderIdentity; h != "" {
		t.Fatalf("released lease still held by %q", h)
	}
	_, rel, err := lease(api, "pod-b/2", "sha256:c", nil).Acquire(ctx, "oci", "r.example.com")
	if err != nil || api.only().Spec.LeaseTransitions != 2 {
		t.Fatalf("after release: %v %+v", err, api.only().Spec)
	}
	rel()
}

func TestExpiredLeaseIsTakenOverWithWarning(t *testing.T) {
	api := newFakeAPI()
	ctx := context.Background()
	past := func() time.Time { return time.Now().Add(-2 * time.Minute) }
	if _, _, err := lease(api, "crashed/1", "sha256:old", past).Acquire(ctx, "oci", "r"); err != nil { // never released
		t.Fatal(err)
	}
	var logs bytes.Buffer
	l := lease(api, "pod-b/2", "sha256:new", nil)
	l.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	_, rel, err := l.Acquire(ctx, "oci", "r")
	if err != nil {
		t.Fatalf("expired lease: %v", err)
	}
	defer rel()
	if !strings.Contains(logs.String(), "more than one configuration") {
		t.Fatalf("a different previous configuration must warn: %s", logs.String())
	}
}

func TestLostLeaseCancelsTheHeldContext(t *testing.T) {
	api := newFakeAPI()
	l := lease(api, "pod-a/1", "c", nil)
	l.RenewEvery = 5 * time.Millisecond
	held, release, err := l.Acquire(context.Background(), "oci", "r")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	api.steal("pod-b/2")
	select {
	case <-held.Done():
		if !errors.Is(context.Cause(held), apply.ErrLockLost) {
			t.Fatalf("cause %v", context.Cause(held))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a stolen lease must cancel the held context")
	}
}

func TestRenewalFailuresLoseTheLeaseAfterItsDuration(t *testing.T) {
	api := newFakeAPI()
	l := lease(api, "pod-a/1", "c", nil)
	l.RenewEvery, l.Duration = 5*time.Millisecond, 30*time.Millisecond
	held, release, err := l.Acquire(context.Background(), "oci", "r")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	api.mu.Lock()
	api.failWrite = errors.New("connection refused")
	api.mu.Unlock()
	select {
	case <-held.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("renewal failing for a whole duration must cancel")
	}
}

func TestConcurrentAcquireHasOneWinner(t *testing.T) {
	api := newFakeAPI()
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, rel, err := lease(api, "pod/"+strconv.Itoa(i), "c", nil).Acquire(context.Background(), "oci", "r")
			if err == nil {
				mu.Lock()
				won++
				mu.Unlock()
				_ = rel // keep held
			} else if !errors.Is(err, apply.ErrLocked) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("%d winners", won)
	}
}
