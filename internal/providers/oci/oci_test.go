package oci

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	orasauth "oras.land/oras-go/v2/registry/remote/auth"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

const (
	mtImage = "application/vnd.oci.image.manifest.v1+json"
	mtIndex = "application/vnd.oci.image.index.v1+json"
)

func adapter(t *testing.T, srv *httptest.Server, cred orasauth.Credential) *Adapter {
	t.Helper()
	a, err := New(Options{
		Endpoint: strings.TrimPrefix(srv.URL, "http://"), PlainHTTP: true, Credential: cred,
		BlockedRealmPrefixes: []netip.Prefix{}, // the fake token realm is on loopback
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func byDigest(ms []core.Manifest) map[core.Digest]core.Manifest {
	out := map[core.Digest]core.Manifest{}
	for _, m := range ms {
		out[m.Digest] = m
	}
	return out
}

func TestContractListManifestsImagesAndTags(t *testing.T) {
	f := newFakeRegistry()
	a1 := f.addImage("team/web", "2026-12-01T10:00:00Z", 100, "v1", "stable")
	a2 := f.addImage("team/web", "", 50, "v2")
	f.addManifest("team/web", mtIndex, map[string]any{"schemaVersion": 2, "manifests": []any{}}, "sha256-"+strings.Repeat("a", 64))
	a := adapter(t, f.start(t), orasauth.EmptyCredential)

	ms, err := a.ListManifests(context.Background(), "team/web")
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 2 {
		t.Fatalf("referrers tag schema must be excluded: %+v", ms)
	}
	got := byDigest(ms)
	m1 := got[core.Digest(a1)]
	if strings.Join(m1.TagNames(), ",") != "stable,v1" || m1.Platform != "linux/amd64" {
		t.Fatalf("m1 = %+v", m1)
	}
	if want := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC); !m1.Created.Equal(want) || !m1.Updated.Equal(want) || !m1.Tags[0].Created.Equal(want) {
		t.Fatalf("dates: %+v", m1)
	}
	if m1.SizeBytes <= 100 || m1.SizeIsBound {
		t.Fatalf("size = config + layers: %+v", m1)
	}
	if !got[core.Digest(a2)].Created.IsZero() {
		t.Fatal("missing created must stay unknown")
	}
	if !slices.IsSortedFunc(ms, func(a, b core.Manifest) int { return strings.Compare(string(a.Digest), string(b.Digest)) }) {
		t.Fatal("manifests must be sorted by digest")
	}
}

func TestContractListManifestsIndexChildren(t *testing.T) {
	f := newFakeRegistry()
	amd := f.addImage("app", "2026-11-01T00:00:00Z", 10)
	arm := f.addImage("app", "2026-11-02T00:00:00Z", 20)
	desc := func(d, arch string) map[string]any {
		b := f.repos["app"].manifests[d].body
		return map[string]any{"mediaType": mtImage, "digest": d, "size": len(b), "platform": map[string]string{"os": "linux", "architecture": arch}}
	}
	missing := map[string]any{"mediaType": mtImage, "digest": "sha256:" + strings.Repeat("0", 64), "size": 7}
	idx := f.addManifest("app", mtIndex, map[string]any{
		"schemaVersion": 2, "mediaType": mtIndex, "manifests": []any{desc(amd, "amd64"), desc(arm, "arm64"), missing},
	}, "v1")
	a := adapter(t, f.start(t), orasauth.EmptyCredential)

	ms, err := a.ListManifests(context.Background(), "app")
	if err != nil {
		t.Fatal(err)
	}
	got := byDigest(ms)
	if len(ms) != 3 {
		t.Fatalf("index + 2 existing children, got %d", len(ms))
	}
	i := got[core.Digest(idx)]
	if len(i.Children) != 3 || !i.SizeIsBound || i.SizeBytes != got[core.Digest(amd)].SizeBytes+got[core.Digest(arm)].SizeBytes+7 {
		t.Fatalf("index = %+v", i)
	}
	if !i.Created.Equal(time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("index created = newest child, got %v", i.Created)
	}
	if c := got[core.Digest(arm)]; c.Platform != "linux/arm64" || !c.IsUntagged() {
		t.Fatalf("child = %+v", c)
	}
}

func TestContractPaginationAndCatalog(t *testing.T) {
	f := newFakeRegistry()
	f.pageSize = 2
	for i, n := range []string{"a", "b", "c", "d", "e"} {
		f.addImage("r"+n, "", i+1, "t1", "t2", "t3")
	}
	a := adapter(t, f.start(t), orasauth.EmptyCredential)
	repos, err := a.ListRepositories(context.Background())
	if err != nil || strings.Join(repos, ",") != "ra,rb,rc,rd,re" {
		t.Fatalf("catalog %v %v", repos, err)
	}
	ms, err := a.ListManifests(context.Background(), "rc")
	if err != nil || len(ms) != 1 || len(ms[0].Tags) != 3 {
		t.Fatalf("tags across pages: %+v %v", ms, err)
	}
}

func TestContractNoCatalog(t *testing.T) {
	f := newFakeRegistry()
	f.noCatalog = true
	_, err := adapter(t, f.start(t), orasauth.EmptyCredential).ListRepositories(context.Background())
	if !errors.Is(err, providers.ErrNoCatalog) {
		t.Fatalf("got %v", err)
	}
}

func TestContractUnknownRepository(t *testing.T) {
	f := newFakeRegistry()
	_, err := adapter(t, f.start(t), orasauth.EmptyCredential).ListManifests(context.Background(), "nope")
	if !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestContractAuthentication(t *testing.T) {
	good := orasauth.Credential{Username: "ci", Password: "pw"}
	tests := []struct {
		name  string
		token string
		cred  orasauth.Credential
		ok    bool
	}{
		{"basic", "", good, true},
		{"basic wrong password", "", orasauth.Credential{Username: "ci", Password: "x"}, false},
		{"bearer token flow", "tok", good, true},
		{"bearer wrong password", "tok", orasauth.Credential{Username: "ci", Password: "x"}, false},
		{"static access token", "tok", orasauth.Credential{AccessToken: "tok"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeRegistry()
			f.user, f.pw, f.token = "ci", "pw", tt.token
			f.addImage("app", "", 1, "v1")
			_, err := adapter(t, f.start(t), tt.cred).ListManifests(context.Background(), "app")
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if !tt.ok && !errors.Is(err, providers.ErrDenied) {
				t.Fatalf("want ErrDenied, got %v", err)
			}
		})
	}
}

func TestContractRetriesOn429(t *testing.T) {
	f := newFakeRegistry()
	f.addImage("app", "", 1, "v1")
	f.throttle = 2
	ms, err := adapter(t, f.start(t), orasauth.EmptyCredential).ListManifests(context.Background(), "app")
	if err != nil || len(ms) != 1 {
		t.Fatalf("%v %v", ms, err)
	}
}

func TestContractDeleteAndUntagAreIdempotent(t *testing.T) {
	f := newFakeRegistry()
	d := f.addImage("app", "", 1, "v1", "v2")
	a := adapter(t, f.start(t), orasauth.EmptyCredential)
	ctx := context.Background()

	if o, err := a.Untag(ctx, "app", "v2"); err != nil || o != providers.Untagged {
		t.Fatalf("untag: %v %v", o, err)
	}
	if o, err := a.Untag(ctx, "app", "v2"); err != nil || o != providers.NoOp {
		t.Fatalf("untag again: %v %v", o, err)
	}
	if _, ok := f.repos["app"].manifests[d]; !ok {
		t.Fatal("untag must keep the manifest")
	}
	if o, err := a.Delete(ctx, "app", core.Digest(d)); err != nil || o != providers.Deleted {
		t.Fatalf("delete: %v %v", o, err)
	}
	if o, err := a.Delete(ctx, "app", core.Digest(d)); err != nil || o != providers.NoOp {
		t.Fatalf("delete again: %v %v", o, err)
	}
	if len(f.repos["app"].tags) != 0 {
		t.Fatal("delete by digest removes its tags")
	}
}

func TestContractMutationErrors(t *testing.T) {
	f := newFakeRegistry()
	d := f.addImage("app", "", 1, "v1")
	f.deletes = false
	a := adapter(t, f.start(t), orasauth.EmptyCredential)
	ctx := context.Background()
	if _, err := a.Delete(ctx, "app", core.Digest(d)); !errors.Is(err, providers.ErrUnsupported) {
		t.Fatalf("deletes disabled: %v", err)
	}
	if _, err := a.Untag(ctx, "app", "v1"); !errors.Is(err, providers.ErrUnsupported) {
		t.Fatalf("untag disabled: %v", err)
	}
	if _, err := a.Untag(ctx, "nope", "v1"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Fatalf("unknown repository: %v", err)
	}
	for _, bad := range []string{"../x", "a/b", "", "-x", strings.Repeat("a", 129)} {
		if _, err := a.Untag(ctx, "app", bad); err == nil {
			t.Fatalf("tag %q must be rejected", bad)
		}
	}
}

func TestContractCosignSignatureTagsAreNotImages(t *testing.T) {
	f := newFakeRegistry()
	img := f.addImage("app", "", 1, "v1")
	sig := f.addImage("app", "", 2, strings.Replace(img, "sha256:", "sha256-", 1)+".sig")
	ms, err := adapter(t, f.start(t), orasauth.EmptyCredential).ListManifests(context.Background(), "app")
	if err != nil {
		t.Fatal(err)
	}
	got := byDigest(ms)
	if got[core.Digest(sig)].ArtifactType != providers.SignatureTagArtifactType || !got[core.Digest(img)].IsImage() {
		t.Fatalf("%+v", ms)
	}
}
