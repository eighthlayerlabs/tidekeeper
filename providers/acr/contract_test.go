package acr

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/Azure/azure-sdk-for-go/sdk/containers/azcontainerregistry"
	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// Contract tests: the adapter against fixture responses shaped after the ACR
// OpenAPI specification (test/fixtures/http/acr). `make test-contract` runs
// every TestContract*.

func host(srv *httptest.Server) string { return strings.TrimPrefix(srv.URL, "http://") }

// staticAdapter authenticates with a scope-map token (GET /oauth2/token).
func staticAdapter(t *testing.T, f *fakeACR, srv *httptest.Server) *Adapter {
	t.Helper()
	a, err := New(Options{
		Endpoint: host(srv), PlainHTTP: true, PageSize: 5,
		Credential:           orasauth.Credential{Username: f.user, Password: f.pw},
		BlockedRealmPrefixes: []netip.Prefix{}, // the fake realm is on loopback
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

type fakeCred struct{ token string }

func (c fakeCred) GetToken(_ context.Context, o policy.TokenRequestOptions) (azcore.AccessToken, error) {
	if len(o.Scopes) != 1 || o.Scopes[0] != entraScope {
		return azcore.AccessToken{}, errors.New("unexpected scopes")
	}
	return azcore.AccessToken{Token: c.token, ExpiresOn: time.Now().Add(time.Hour)}, nil
}

// entraAdapter uses the real azcontainerregistry exchange client against the fake.
func entraAdapter(t *testing.T, srv *httptest.Server, now func() time.Time) (*Adapter, *entraSource) {
	t.Helper()
	ex, err := azcontainerregistry.NewAuthenticationClient(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	src := &entraSource{cred: fakeCred{"entra-token"}, exchange: ex, host: host(srv), now: now}
	a, err := New(Options{Endpoint: host(srv), PlainHTTP: true, CredentialFunc: src.credential, BlockedRealmPrefixes: []netip.Prefix{}})
	if err != nil {
		t.Fatal(err)
	}
	return a, src
}

func byDigest(ms []core.Manifest) map[string]core.Manifest {
	out := map[string]core.Manifest{}
	for _, m := range ms {
		out[string(m.Digest)[7:8]] = m // fixtures use sha256:<n repeated>
	}
	return out
}

func TestContractListManifests(t *testing.T) {
	f := newFakeACR(t)
	ms, err := staticAdapter(t, f, f.start()).ListManifests(context.Background(), "team/web")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 9 {
		t.Fatalf("both pages must be listed, got %d", len(ms))
	}
	m := byDigest(ms)
	idx := m["1"]
	if len(idx.Children) != 2 || !idx.SizeIsBound || idx.SizeBytes != 2100 || idx.TagNames()[0] != "v2.0.0" {
		t.Fatalf("index: %+v", idx)
	}
	if !idx.Created.Equal(time.Date(2026, 11, 20, 10, 0, 0, 123456700, time.UTC)) || !idx.Updated.Equal(time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("index dates: %v %v", idx.Created, idx.Updated)
	}
	if c := m["3"]; !c.IsUntagged() || c.Platform != "linux/arm64" || c.SizeBytes != 1100 {
		t.Fatalf("child: %+v", c)
	}
	old := m["4"]
	if strings.Join(old.TagNames(), ",") != "stable,v1.0.0" || !old.Tags[0].Updated.Equal(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("per-tag dates: %+v", old.Tags)
	}
	if !m["5"].Immutable || !m["9"].Immutable || old.Immutable {
		t.Fatal("manifest delete lock and tag write lock must make the manifest immutable")
	}
	if m["6"].ArtifactType != "application/vnd.cncf.helm.config.v1+json" || m["6"].IsImage() {
		t.Fatalf("helm chart: %+v", m["6"])
	}
	if m["7"].ArtifactType != providers.SignatureTagArtifactType {
		t.Fatalf("cosign signature: %+v", m["7"])
	}
	if !m["8"].IsUntagged() || !m["8"].IsImage() {
		t.Fatalf("untagged image: %+v", m["8"])
	}
}

func TestContractCatalog(t *testing.T) {
	f := newFakeACR(t)
	srv := f.start()
	repos, err := staticAdapter(t, f, srv).ListRepositories(context.Background())
	if err != nil || strings.Join(repos, ",") != "team/api,team/web,tools/base" {
		t.Fatalf("%v %v", repos, err)
	}
	f.noCatalog = true
	if _, err := staticAdapter(t, f, srv).ListRepositories(context.Background()); !errors.Is(err, providers.ErrNoCatalog) {
		t.Fatalf("scope-map tokens cannot list the catalog: %v", err)
	}
}

func TestContractEntraExchangeAndRenewal(t *testing.T) {
	f := newFakeACR(t)
	srv := f.start()
	now := time.Now()
	a, src := entraAdapter(t, srv, func() time.Time { return now })
	ctx := context.Background()
	for range 3 {
		if _, err := a.ListManifests(ctx, "team/web"); err != nil {
			t.Fatal(err)
		}
	}
	if f.exchanges != 1 {
		t.Fatalf("refresh token must be cached, exchanges=%d", f.exchanges)
	}
	now = now.Add(3 * time.Hour) // past exp - renewBefore
	if _, err := src.credential(ctx, host(srv)); err != nil || f.exchanges != 2 {
		t.Fatalf("expired refresh token must be renewed: %v exchanges=%d", err, f.exchanges)
	}
	if c, _ := src.credential(ctx, "evil.example.com"); c != orasauth.EmptyCredential {
		t.Fatal("credentials must never go to another host")
	}
	src.cred = fakeCred{"wrong"}
	src.refresh = ""
	if _, err := src.credential(ctx, host(srv)); err == nil {
		t.Fatal("a rejected exchange must fail")
	}
}

func TestContractRetries(t *testing.T) {
	f := newFakeACR(t)
	f.throttle, f.failures = 2, 2
	if _, err := staticAdapter(t, f, f.start()).ListManifests(context.Background(), "team/web"); err != nil {
		t.Fatalf("429 with Retry-After and 503 are retried: %v", err)
	}
}

func TestContractAuthFailures(t *testing.T) {
	f := newFakeACR(t)
	srv := f.start()
	a, err := New(Options{Endpoint: host(srv), PlainHTTP: true, Credential: orasauth.Credential{Username: "x", Password: "y"}, BlockedRealmPrefixes: []netip.Prefix{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ListManifests(context.Background(), "team/web"); !errors.Is(err, providers.ErrDenied) {
		t.Fatalf("wrong credentials: want ErrDenied, got %v", err)
	}
}

func TestContractDeleteAndUntag(t *testing.T) {
	f := newFakeACR(t)
	a := staticAdapter(t, f, f.start())
	ctx := context.Background()
	d := core.Digest("sha256:" + strings.Repeat("4", 64))
	for _, want := range []providers.Outcome{providers.Deleted, providers.NoOp} {
		if o, err := a.Delete(ctx, "team/web", d); err != nil || o != want {
			t.Fatalf("delete: %v %v want %v", o, err, want)
		}
	}
	for _, want := range []providers.Outcome{providers.Untagged, providers.NoOp} {
		if o, err := a.Untag(ctx, "team/web", "stable"); err != nil || o != want {
			t.Fatalf("untag: %v %v want %v", o, err, want)
		}
	}
	if _, err := a.Untag(ctx, "team/web", "../x"); err == nil {
		t.Fatal("invalid tag must be rejected")
	}
	if _, err := a.Untag(ctx, "team/missing", "v1"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Fatalf("unknown repository: %v", err)
	}
	if _, err := a.ListManifests(ctx, "team/missing"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Fatalf("unknown repository listing: %v", err)
	}
}

func TestContractPreflightProbes(t *testing.T) {
	f := newFakeACR(t)
	a := staticAdapter(t, f, f.start())
	ctx := context.Background()
	if _, err := a.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if ok, err := a.RepositoryExists(ctx, "team/web"); !ok || err != nil {
		t.Fatalf("exists: %v %v", ok, err)
	}
	if ok, err := a.RepositoryExists(ctx, "team/missing"); ok || err != nil {
		t.Fatalf("missing: %v %v", ok, err)
	}
	if p, _, err := a.DeletePermission(ctx, "team/web"); p != providers.PermissionUnverifiable || err != nil {
		t.Fatalf("opaque token: %v %v", p, err)
	}
	if a.Endpoint().Host == "" {
		t.Fatal("endpoint")
	}

	// ACR access tokens are JWTs with an access claim.
	g := newFakeACR(t)
	g.access = jwtWithAccess("team/web", "pull", "delete")
	if p, _, err := staticAdapter(t, g, g.start()).DeletePermission(ctx, "team/web"); p != providers.PermissionGranted || err != nil {
		t.Fatalf("jwt: %v %v", p, err)
	}
}

func jwtWithAccess(repo string, actions ...string) string {
	enc := base64.RawURLEncoding.EncodeToString
	claims := fmt.Sprintf(`{"access":[{"type":"repository","name":%q,"actions":[%s]}]}`, repo, `"`+strings.Join(actions, `","`)+`"`)
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(claims)) + ".sig"
}
