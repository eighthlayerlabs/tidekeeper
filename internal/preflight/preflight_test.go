package preflight

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

var now = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// fakeProber is a registry whose answers each test sets.
type fakeProber struct {
	ep       providers.Endpoint
	pingErr  error
	date     time.Time
	repos    map[string]bool
	perm     providers.Permission
	permErr  error
	catalog  []string
	catalogE error
}

func (f *fakeProber) Endpoint() providers.Endpoint            { return f.ep }
func (f *fakeProber) Ping(context.Context) (time.Time, error) { return f.date, f.pingErr }
func (f *fakeProber) RepositoryExists(_ context.Context, r string) (bool, error) {
	return f.repos[r], nil
}

func (f *fakeProber) DeletePermission(context.Context, string) (providers.Permission, string, error) {
	return f.perm, "detail", f.permErr
}

func (f *fakeProber) ListRepositories(context.Context) ([]string, error) {
	return f.catalog, f.catalogE
}

func (f *fakeProber) ListManifests(context.Context, string) ([]core.Manifest, error) {
	return nil, nil
}

func (f *fakeProber) Delete(context.Context, string, core.Digest) (providers.Outcome, error) {
	return "", nil
}

func (f *fakeProber) Untag(context.Context, string, string) (providers.Outcome, error) {
	return "", nil
}

// healthy returns a prober reachable through a local plain-HTTP listener.
func healthy(t *testing.T) *fakeProber {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	return &fakeProber{
		ep: providers.Endpoint{Host: strings.TrimPrefix(srv.URL, "http://"), PlainHTTP: true}, date: now,
		repos: map[string]bool{"team/web": true}, perm: providers.PermissionGranted,
	}
}

type fakeNet struct {
	realNet
	dnsErr error
}

func (n fakeNet) LookupHost(ctx context.Context, h string) ([]string, error) {
	if n.dnsErr != nil {
		return nil, n.dnsErr
	}
	return n.realNet.LookupHost(ctx, h)
}

func run(t *testing.T, p providers.Provider, mutate func(*Options, *config.Registry)) RegistryResult {
	t.Helper()
	r := config.Registry{Name: "main", Discovery: &config.Discovery{Repositories: []string{"team/web"}}}
	o := Options{
		File: &config.File{Registries: []config.Registry{r}}, Now: now,
		Open: func(*config.Registry) (providers.Provider, error) { return p, nil },
		Net:  fakeNet{realNet: realNet{dialer: &net.Dialer{Timeout: time.Second}}},
	}
	if mutate != nil {
		mutate(&o, &o.File.Registries[0])
	}
	return Run(context.Background(), o).Registries[0]
}

func codes(r RegistryResult, s validate.Status) string {
	var out []string
	for _, c := range r.Checks {
		if c.Status == s {
			out = append(out, c.Code)
		}
	}
	return strings.Join(out, ",")
}

func TestHealthyRegistry(t *testing.T) {
	res := run(t, healthy(t), nil)
	if res.Failed() || !res.Reachable || codes(res, validate.StatusOK) != "dns,tcp,credentials,clock,repository,delete-permission" {
		t.Fatalf("%+v", res.Checks)
	}
}

// TestEveryFailureBlocksApply: each failure the spec lists (F6 acceptance)
// fails phase 6 for the registry, which blocks its apply.
func TestEveryFailureBlocksApply(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(*fakeProber, *Options, *config.Registry)
		code      string
		reachable bool
	}{
		{"dns", func(_ *fakeProber, o *Options, _ *config.Registry) {
			o.Net = fakeNet{realNet: realNet{dialer: &net.Dialer{}}, dnsErr: errors.New("no such host")}
		}, "dns", false},
		{"tcp", func(p *fakeProber, _ *Options, _ *config.Registry) { p.ep.Host = closedPort(t) }, "tcp", false},
		{"credentials", func(p *fakeProber, _ *Options, _ *config.Registry) { p.pingErr = providers.ErrDenied }, "credentials", false},
		{"api", func(p *fakeProber, _ *Options, _ *config.Registry) { p.pingErr = errors.New("503") }, "api", false},
		{"clock", func(p *fakeProber, _ *Options, _ *config.Registry) { p.date = now.Add(-6 * time.Minute) }, "clock", true},
		{"missing repository", func(p *fakeProber, _ *Options, _ *config.Registry) { p.repos = nil }, "repository", true},
		{"no catalog", func(p *fakeProber, _ *Options, r *config.Registry) {
			r.Discovery, p.catalogE = nil, providers.ErrNoCatalog
		}, "repository", true},
		{"delete denied while applying", func(p *fakeProber, o *Options, _ *config.Registry) {
			p.perm = providers.PermissionDenied
			o.ApplyRequested = func(*config.Registry) bool { return true }
		}, "delete-permission", true},
		{"unverifiable but required", func(p *fakeProber, _ *Options, r *config.Registry) {
			p.perm = providers.PermissionUnverifiable
			r.Preflight = &config.PreflightSettings{RequireVerifiedDeletePermission: true}
		}, "delete-permission", true},
		{"permission check error", func(p *fakeProber, _ *Options, _ *config.Registry) { p.permErr = errors.New("boom") }, "delete-permission", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := healthy(t)
			res := run(t, p, func(o *Options, r *config.Registry) { tt.setup(p, o, r) })
			if !res.Failed() || codes(res, validate.StatusFail) != tt.code || res.Reachable != tt.reachable {
				t.Fatalf("failed=%v fail codes=%q reachable=%v: %+v", res.Failed(), codes(res, validate.StatusFail), res.Reachable, res.Checks)
			}
			if b := res.Blockers(); len(b) != 1 || !strings.HasPrefix(b[0], "preflight "+tt.code+": registry main: ") {
				t.Fatalf("blockers %v", b)
			}
		})
	}
}

func TestWarningsDoNotBlock(t *testing.T) {
	for _, setup := range []func(*fakeProber, *config.Registry){
		func(p *fakeProber, _ *config.Registry) { p.perm = providers.PermissionDenied }, // plan only
		func(p *fakeProber, _ *config.Registry) { p.perm = providers.PermissionUnverifiable },
		func(p *fakeProber, _ *config.Registry) { p.date = time.Time{} },
		func(p *fakeProber, r *config.Registry) {
			p.repos, r.Preflight = map[string]bool{}, &config.PreflightSettings{MissingRepositories: "warn"}
		},
	} {
		p := healthy(t)
		res := run(t, p, func(_ *Options, r *config.Registry) { setup(p, r) })
		if res.Failed() || codes(res, validate.StatusWarn) == "" {
			t.Fatalf("%+v", res.Checks)
		}
	}
}

func TestTLSFailures(t *testing.T) {
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	p := healthy(t)
	p.ep = providers.Endpoint{Host: strings.TrimPrefix(srv.URL, "https://")}
	res := run(t, p, nil)
	if codes(res, validate.StatusFail) != "tls" || !strings.Contains(res.Checks[len(res.Checks)-1].Message, "certificate") {
		t.Fatalf("untrusted certificate must fail: %+v", res.Checks)
	}
	p.ep.TLS = srv.Client().Transport.(*http.Transport).TLSClientConfig // trusts the test CA
	if res := run(t, p, nil); res.Failed() {
		t.Fatalf("trusted CA: %+v", res.Checks)
	}
}

func TestAdapterErrors(t *testing.T) {
	r := config.Registry{Name: "main"}
	o := Options{File: &config.File{Registries: []config.Registry{r}}, Open: func(*config.Registry) (providers.Provider, error) {
		return nil, errors.New("bad credentials file")
	}}
	if res := Run(context.Background(), o).Registries[0]; codes(res, validate.StatusFail) != "adapter" {
		t.Fatalf("%+v", res.Checks)
	}
}

func TestResultAggregation(t *testing.T) {
	ok := RegistryResult{Name: "a", Checks: []validate.Check{{Status: validate.StatusOK}}}
	warn := RegistryResult{Name: "b", Checks: []validate.Check{{Status: validate.StatusWarn}}}
	bad := RegistryResult{Name: "c", Checks: []validate.Check{{Status: validate.StatusFail}}}
	tests := []struct {
		regs  []RegistryResult
		code  int
		phase validate.Status
	}{
		{nil, 0, validate.StatusOK},
		{[]RegistryResult{ok, warn}, 0, validate.StatusWarn},
		{[]RegistryResult{ok, bad}, 80, validate.StatusFail},
		{[]RegistryResult{bad}, 60, validate.StatusFail},
	}
	for _, tt := range tests {
		r := Result{Registries: tt.regs}
		if r.ExitCode() != tt.code || r.Phase().Status != tt.phase || r.Phase().Number != 6 {
			t.Errorf("%v: exit %d phase %s", tt.regs, r.ExitCode(), r.Phase().Status)
		}
	}
	if (Result{Registries: []RegistryResult{ok, bad}}).ByName()["c"].Name != "c" {
		t.Fatal("ByName")
	}
}

func TestRegistryFilter(t *testing.T) {
	o := Options{
		File:     &config.File{Registries: []config.Registry{{Name: "a"}, {Name: "b"}}},
		Registry: "b",
		Open:     func(*config.Registry) (providers.Provider, error) { return nil, errors.New("x") },
	}
	if res := Run(context.Background(), o); len(res.Registries) != 1 || res.Registries[0].Name != "b" {
		t.Fatalf("%+v", res)
	}
}

// closedPort returns a local address nothing listens on.
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	return addr
}

// TestClockMessageIsStable: the clock blocker ends up in the plan, so it must
// not carry the measured skew (it changes every second and the plan hash
// would differ between two plans of the same state).
func TestClockMessageIsStable(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	msg := func(server time.Time) string {
		c := &checks{name: "r"}
		checkClock(now, server, c)
		return c.list[0].Message
	}
	ahead := msg(now.Add(-500 * time.Hour))
	if ahead != msg(now.Add(-500*time.Hour-time.Second)) || !strings.Contains(ahead, "ahead of") {
		t.Fatalf("unstable or wrong message: %q", ahead)
	}
	if behind := msg(now.Add(time.Hour)); !strings.Contains(behind, "behind") {
		t.Fatalf("%q", behind)
	}
}
