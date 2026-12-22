package lock

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
	"github.com/eighthlayerlabs/tidekeeper/internal/kube"
)

// Lease timing (ADR 0015).
const (
	DefaultLeaseDuration = 60 * time.Second
	DefaultRenewEvery    = 20 * time.Second
	microTime            = "2006-01-02T15:04:05.000000Z07:00"
	annotationConfig     = "tidekeeper.dev/config-hash"
	annotationVersion    = "tidekeeper.dev/version"
)

// API is the part of the Kubernetes client a Lease needs.
type API interface {
	Get(ctx context.Context, path string, out any) error
	Create(ctx context.Context, path string, obj, out any) error
	Update(ctx context.Context, path string, obj, out any) error
}

var _ API = (*kube.Client)(nil)

// Lease is the in-cluster lock: a coordination.k8s.io/v1 Lease per
// registry in Namespace, renewed while held.
type Lease struct {
	API        API
	Namespace  string
	Holder     string // <pod name>/<run id>
	ConfigHash string
	Version    string
	Duration   time.Duration // default 60s
	RenewEvery time.Duration // default 20s
	Now        func() time.Time
	Logger     *slog.Logger
}

type leaseObject struct {
	APIVersion string        `json:"apiVersion"`
	Kind       string        `json:"kind"`
	Metadata   leaseMetadata `json:"metadata"`
	Spec       leaseSpec     `json:"spec"`
}

type leaseMetadata struct {
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace,omitempty"`
	ResourceVersion string            `json:"resourceVersion,omitempty"`
	Annotations     map[string]string `json:"annotations,omitempty"`
}

type leaseSpec struct {
	HolderIdentity       string `json:"holderIdentity,omitempty"`
	LeaseDurationSeconds int    `json:"leaseDurationSeconds,omitempty"`
	AcquireTime          string `json:"acquireTime,omitempty"`
	RenewTime            string `json:"renewTime,omitempty"`
	LeaseTransitions     int    `json:"leaseTransitions,omitempty"`
}

func (l Lease) defaults() Lease {
	if l.Duration <= 0 {
		l.Duration = DefaultLeaseDuration
	}
	if l.RenewEvery <= 0 {
		l.RenewEvery = DefaultRenewEvery
	}
	if l.Now == nil {
		l.Now = time.Now
	}
	if l.Logger == nil {
		l.Logger = slog.New(slog.DiscardHandler)
	}
	return l
}

func (l Lease) collection() string {
	return "/apis/coordination.k8s.io/v1/namespaces/" + url.PathEscape(l.Namespace) + "/leases"
}

// Acquire takes the registry's Lease, or returns apply.ErrLocked when a
// live holder has it. The returned context is cancelled with
// apply.ErrLockLost if renewing fails for a whole lease duration or another
// holder takes over.
func (l Lease) Acquire(ctx context.Context, provider, endpoint string) (context.Context, func(), error) {
	l = l.defaults()
	name := Name(provider, endpoint)
	obj, err := l.take(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	held, cancel := context.WithCancelCause(ctx)
	r := &renewer{l: l, obj: obj, done: make(chan struct{}), cancel: cancel}
	r.wg.Add(1)
	go r.loop()
	return held, r.release, nil
}

// take creates the Lease or updates an expired or released one.
func (l Lease) take(ctx context.Context, name string) (leaseObject, error) {
	var cur leaseObject
	err := l.API.Get(ctx, l.collection()+"/"+url.PathEscape(name), &cur)
	switch {
	case kube.IsStatus(err, http.StatusNotFound):
		obj := l.held(leaseObject{APIVersion: "coordination.k8s.io/v1", Kind: "Lease", Metadata: leaseMetadata{Name: name, Namespace: l.Namespace}}, true)
		var out leaseObject
		if err := l.API.Create(ctx, l.collection(), obj, &out); err != nil {
			return leaseObject{}, l.conflict(err, name)
		}
		return out, nil
	case err != nil:
		return leaseObject{}, fmt.Errorf("lease %s/%s: %w", l.Namespace, name, err)
	}
	if h := cur.Spec.HolderIdentity; h != "" && !l.expired(cur) {
		return leaseObject{}, fmt.Errorf("%w: lease %s/%s held by %s", apply.ErrLocked, l.Namespace, name, h)
	}
	if prev := cur.Metadata.Annotations[annotationConfig]; prev != "" && prev != l.ConfigHash {
		l.Logger.Warn("registry managed by more than one configuration: the previous holder of its lease used another configuration (one registry, one owner)",
			"lease", name, "previousConfigHash", prev, "configHash", l.ConfigHash)
	}
	var out leaseObject
	if err := l.API.Update(ctx, l.collection()+"/"+url.PathEscape(name), l.held(cur, true), &out); err != nil {
		return leaseObject{}, l.conflict(err, name)
	}
	return out, nil
}

// conflict maps a 409 (another run won the race) to ErrLocked.
func (l Lease) conflict(err error, name string) error {
	if kube.IsStatus(err, http.StatusConflict) {
		return fmt.Errorf("%w: lease %s/%s taken concurrently", apply.ErrLocked, l.Namespace, name)
	}
	return fmt.Errorf("lease %s/%s: %w", l.Namespace, name, err)
}

func (l Lease) expired(o leaseObject) bool {
	renew, err := time.Parse(microTime, o.Spec.RenewTime)
	if err != nil {
		return true
	}
	d := time.Duration(o.Spec.LeaseDurationSeconds) * time.Second
	return l.Now().After(renew.Add(d))
}

// held returns o marked as held by this run now (acquire also sets the
// acquire time and counts a transition).
func (l Lease) held(o leaseObject, acquire bool) leaseObject {
	now := l.Now().UTC().Format(microTime)
	o.Spec.HolderIdentity, o.Spec.RenewTime = l.Holder, now
	o.Spec.LeaseDurationSeconds = int(l.Duration / time.Second)
	if acquire {
		o.Spec.AcquireTime = now
		o.Spec.LeaseTransitions++
		o.Metadata.Annotations = map[string]string{annotationConfig: l.ConfigHash, annotationVersion: l.Version}
	}
	return o
}

type renewer struct {
	l      Lease
	mu     sync.Mutex
	obj    leaseObject
	done   chan struct{}
	once   sync.Once
	wg     sync.WaitGroup
	cancel context.CancelCauseFunc
}

func (r *renewer) loop() {
	defer r.wg.Done()
	t := time.NewTicker(r.l.RenewEvery)
	defer t.Stop()
	last := r.l.Now()
	for {
		select {
		case <-r.done:
			return
		case <-t.C:
		}
		err := r.renew()
		switch {
		case err == nil:
			last = r.l.Now()
		case kube.IsStatus(err, http.StatusConflict) || r.l.Now().Sub(last) >= r.l.Duration:
			r.l.Logger.Error("registry lock lost; stopping", "lease", r.obj.Metadata.Name, "error.message", err.Error())
			r.cancel(apply.ErrLockLost)
			return
		default:
			r.l.Logger.Warn("cannot renew the registry lease; retrying", "lease", r.obj.Metadata.Name, "error.message", err.Error())
		}
	}
}

func (r *renewer) renew() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), r.l.RenewEvery)
	defer cancel()
	var out leaseObject
	if err := r.l.API.Update(ctx, r.l.collection()+"/"+url.PathEscape(r.obj.Metadata.Name), r.l.held(r.obj, false), &out); err != nil {
		return err
	}
	r.obj = out
	return nil
}

// release stops renewing and clears the holder so the next run need not
// wait for expiry. Failures only delay the next run by one lease duration.
func (r *renewer) release() {
	r.once.Do(func() {
		close(r.done)
		r.wg.Wait()
		r.cancel(context.Canceled)
		r.mu.Lock()
		defer r.mu.Unlock()
		o := r.obj
		o.Spec.HolderIdentity, o.Spec.RenewTime = "", ""
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var out leaseObject
		if err := r.l.API.Update(ctx, r.l.collection()+"/"+url.PathEscape(o.Metadata.Name), o, &out); err != nil && !errors.Is(err, context.Canceled) {
			r.l.Logger.Warn("cannot release the registry lease; it expires on its own", "lease", o.Metadata.Name, "error.message", err.Error())
		}
	})
}
