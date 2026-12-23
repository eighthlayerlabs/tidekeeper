//go:build harbor

// Tests of the Harbor adapter against the throwaway local Harbor started by
// `make harbor-up`. Run with `make test-harbor`. Each run creates its own
// project, robot accounts and immutability rule with the admin account, so
// Harbor can be reused between runs.
package harbor_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/harbor"
	"github.com/eighthlayerlabs/tidekeeper/test/integration/seed"
)

var (
	endpoint  = envOr("TK_HARBOR", "localhost:8080")
	adminPass = os.Getenv("TK_HARBOR_ADMIN_PASSWORD")
	project   = fmt.Sprintf("tk%d", time.Now().UnixNano())
	amd64     = seed.Platform{OS: "linux", Arch: "amd64"}
	arm64     = seed.Platform{OS: "linux", Arch: "arm64"}
)

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// admin calls the Harbor API as admin and decodes the answer into out.
func admin(t *testing.T, method, path string, body, out any) http.Header {
	t.Helper()
	var r *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	} else {
		r = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, "http://"+endpoint+"/api/v2.0"+path, r)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("admin", adminPass)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		var e bytes.Buffer
		_, _ = e.ReadFrom(resp.Body)
		t.Fatalf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, e.String())
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	return resp.Header
}

type robot struct{ Name, Secret string }

// newRobot creates a project robot account with the given access.
func newRobot(t *testing.T, name string, access ...string) robot {
	t.Helper()
	var acl []map[string]string
	for _, a := range access {
		res, act, _ := strings.Cut(a, ":")
		acl = append(acl, map[string]string{"resource": res, "action": act})
	}
	var r robot
	admin(t, http.MethodPost, "/robots", map[string]any{
		"name": name, "level": "project", "duration": -1,
		"permissions": []any{map[string]any{"kind": "project", "namespace": project, "access": acl}},
	}, &r)
	return r
}

// readAccess is what plan needs; the pull/push pair serves tag resolution
// and usage snapshots through the Distribution API.
var readAccess = []string{"repository:list", "repository:pull", "repository:push", "artifact:list", "artifact:read", "tag:list"}

var fixture struct {
	writer, reader robot
	pusher         seed.Pusher
}

func TestMain(m *testing.M) {
	if adminPass == "" {
		fmt.Fprintln(os.Stderr, "TK_HARBOR_ADMIN_PASSWORD is not set: run 'make test-harbor' after 'make harbor-up'")
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// setup creates the run's project, robots and immutability rule once.
func setup(t *testing.T) {
	t.Helper()
	if fixture.writer.Name != "" {
		return
	}
	admin(t, http.MethodPost, "/projects", map[string]any{"project_name": project, "metadata": map[string]string{"public": "false"}}, nil)
	var p struct {
		ID int64 `json:"project_id"`
	}
	admin(t, http.MethodGet, "/projects/"+project, nil, &p)
	admin(t, http.MethodPost, fmt.Sprintf("/projects/%d/immutabletagrules", p.ID), map[string]any{
		"action": "immutable", "template": "immutable_template", "disabled": false,
		"tag_selectors":   []any{map[string]string{"kind": "doublestar", "decoration": "matches", "pattern": "locked-*"}},
		"scope_selectors": map[string]any{"repository": []any{map[string]string{"kind": "doublestar", "decoration": "repoMatches", "pattern": "**"}}},
	}, nil)
	fixture.writer = newRobot(t, "writer", append(slices.Clone(readAccess), "artifact:delete", "tag:delete")...)
	fixture.reader = newRobot(t, "reader", readAccess...)
	fixture.pusher = seed.Pusher{Endpoint: endpoint, Username: fixture.writer.Name, Password: fixture.writer.Secret}
}

func adapter(t *testing.T, r robot) *harbor.Adapter {
	t.Helper()
	a, err := harbor.New(harbor.Options{Endpoint: endpoint, PlainHTTP: true, Username: r.Name, Password: r.Secret, PageSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func push(t *testing.T, repo, layer string, tags ...string) ocispec.Descriptor {
	t.Helper()
	d, err := fixture.pusher.Image(t.Context(), project+"/"+repo, time.Now().Add(-48*time.Hour), amd64, layer, tags...)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func find(ms []core.Manifest, d ocispec.Descriptor) *core.Manifest {
	for i := range ms {
		if string(ms[i].Digest) == d.Digest.String() {
			return &ms[i]
		}
	}
	return nil
}

func list(t *testing.T, a *harbor.Adapter, repo string) []core.Manifest {
	t.Helper()
	ms, err := a.ListManifests(t.Context(), project+"/"+repo)
	if err != nil {
		t.Fatal(err)
	}
	return ms
}

// TestListing covers pagination (page size 2), tags, dates, platforms and
// the untagged index children Harbor leaves out of its listings.
func TestListing(t *testing.T) {
	setup(t)
	a := adapter(t, fixture.reader)
	one := push(t, "list", "one", "v1", "stable")
	two := push(t, "list", "two", "v2")
	three := push(t, "list", "three", "v3")
	c1, err := fixture.pusher.Image(t.Context(), project+"/list", time.Now(), amd64, "child-amd64")
	if err != nil {
		t.Fatal(err)
	}
	c2, err := fixture.pusher.Image(t.Context(), project+"/list", time.Now(), arm64, "child-arm64")
	if err != nil {
		t.Fatal(err)
	}
	idx, err := fixture.pusher.Index(t.Context(), project+"/list", []ocispec.Descriptor{c1, c2}, []seed.Platform{amd64, arm64}, "multi")
	if err != nil {
		t.Fatal(err)
	}

	ms := list(t, a, "list")
	if len(ms) != 6 {
		t.Fatalf("want 6 manifests (3 images, an index, 2 children), got %d", len(ms))
	}
	m := find(ms, one)
	if m == nil || !slices.Equal(m.TagNames(), []string{"stable", "v1"}) || m.Platform != "linux/amd64" {
		t.Fatalf("image one: %+v", m)
	}
	if m.Created.IsZero() || time.Since(m.Created) > time.Hour {
		t.Errorf("created should be the push time (just now), got %s", m.Created)
	}
	if m.Updated.Before(m.Created) {
		t.Errorf("updated %s before created %s", m.Updated, m.Created)
	}
	for _, d := range []ocispec.Descriptor{two, three, c1, c2} {
		if find(ms, d) == nil {
			t.Errorf("%s missing", d.Digest)
		}
	}
	ix := find(ms, idx)
	if ix == nil || len(ix.Children) != 2 || !ix.SizeIsBound {
		t.Fatalf("index: %+v", ix)
	}
	if ch := find(ms, c2); ch == nil || len(ch.Tags) != 0 || ch.Platform != "linux/arm64" {
		t.Errorf("child: %+v", ch)
	}

	repos, err := a.ListRepositories(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(repos, project+"/list") {
		t.Errorf("repositories %v lack %s/list", repos, project)
	}
	if _, err := a.ListManifests(t.Context(), project+"/absent"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent repository: want ErrRepositoryNotFound, got %v", err)
	}
}

// TestDeleteAndUntag covers delete by digest, untag, and that repeating
// either is a no-op.
func TestDeleteAndUntag(t *testing.T) {
	setup(t)
	a := adapter(t, fixture.writer)
	repo := project + "/mutate"
	gone := push(t, "mutate", "gone", "old")
	kept := push(t, "mutate", "kept", "a", "b")

	if got, err := a.Delete(t.Context(), repo, core.Digest(gone.Digest)); err != nil || got != providers.Deleted {
		t.Fatalf("delete: %v %v", got, err)
	}
	if got, err := a.Delete(t.Context(), repo, core.Digest(gone.Digest)); err != nil || got != providers.NoOp {
		t.Errorf("delete again: want noop, got %v %v", got, err)
	}
	if got, err := a.Untag(t.Context(), repo, "a"); err != nil || got != providers.Untagged {
		t.Fatalf("untag: %v %v", got, err)
	}
	if got, err := a.Untag(t.Context(), repo, "a"); err != nil || got != providers.NoOp {
		t.Errorf("untag again: want noop, got %v %v", got, err)
	}
	ms := list(t, a, "mutate")
	if find(ms, gone) != nil {
		t.Error("deleted artifact still listed")
	}
	if m := find(ms, kept); m == nil || !slices.Equal(m.TagNames(), []string{"b"}) {
		t.Errorf("after untag: %+v", m)
	}
	if _, err := a.Delete(t.Context(), repo, "b"); err == nil {
		t.Error("delete by tag must be refused before any request")
	}
}

// TestHarborRefusals covers immutable tags and children of an index (412),
// and a robot account without delete permission.
func TestHarborRefusals(t *testing.T) {
	setup(t)
	a := adapter(t, fixture.writer)
	repo := project + "/refuse"
	locked := push(t, "refuse", "locked", "locked-1", "other")
	c1, err := fixture.pusher.Image(t.Context(), repo, time.Now(), amd64, "refuse-child")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.pusher.Index(t.Context(), repo, []ocispec.Descriptor{c1}, []seed.Platform{amd64}, "idx"); err != nil {
		t.Fatal(err)
	}

	m := find(list(t, a, "refuse"), locked)
	if m == nil || !m.Immutable {
		t.Fatalf("an artifact with an immutable tag must be Immutable: %+v", m)
	}
	if _, err := a.Delete(t.Context(), repo, core.Digest(locked.Digest)); err == nil || !strings.Contains(err.Error(), "412") {
		t.Errorf("delete of an immutable artifact: want a 412 refusal, got %v", err)
	}
	if _, err := a.Untag(t.Context(), repo, "locked-1"); err == nil {
		t.Error("untag of an immutable tag must fail")
	}
	if got, err := a.Untag(t.Context(), repo, "other"); err != nil || got != providers.Untagged {
		t.Errorf("a mutable tag on an immutable artifact can be removed: %v %v", got, err)
	}
	if _, err := a.Delete(t.Context(), repo, core.Digest(c1.Digest)); err == nil || !strings.Contains(err.Error(), "412") {
		t.Errorf("delete of an index child: want a 412 refusal, got %v", err)
	}

	// An index with an immutable tag: Harbor's source deletes children before
	// checking the root's tags (docs/providers/harbor.md §4). Is it atomic?
	k1, err := fixture.pusher.Image(t.Context(), repo, time.Now(), amd64, "locked-child-amd64")
	if err != nil {
		t.Fatal(err)
	}
	k2, err := fixture.pusher.Image(t.Context(), repo, time.Now(), arm64, "locked-child-arm64")
	if err != nil {
		t.Fatal(err)
	}
	lockedIdx, err := fixture.pusher.Index(t.Context(), repo, []ocispec.Descriptor{k1, k2}, []seed.Platform{amd64, arm64}, "locked-idx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Delete(t.Context(), repo, core.Digest(lockedIdx.Digest)); err == nil || !strings.Contains(err.Error(), "412") {
		t.Errorf("delete of an immutable index: want a 412 refusal, got %v", err)
	}
	after := list(t, a, "refuse")
	for _, d := range []ocispec.Descriptor{lockedIdx, k1, k2} {
		if find(after, d) == nil {
			t.Errorf("%s gone after a refused index delete: the delete is not atomic", d.Digest)
		}
	}

	r := adapter(t, fixture.reader)
	if p, detail, err := r.DeletePermission(t.Context(), repo); err != nil || p != providers.PermissionDenied {
		t.Errorf("reader: want denied, got %v %q %v", p, detail, err)
	}
	if p, _, err := a.DeletePermission(t.Context(), repo); err != nil || p != providers.PermissionGranted {
		t.Errorf("writer: want granted, got %v %v", p, err)
	}
	if _, err := r.Delete(t.Context(), repo, core.Digest(c1.Digest)); !errors.Is(err, providers.ErrDenied) {
		t.Errorf("reader delete: want ErrDenied, got %v", err)
	}
	if ok, err := r.RepositoryExists(t.Context(), repo); err != nil || !ok {
		t.Errorf("exists: %v %v", ok, err)
	}
	if ok, err := r.RepositoryExists(t.Context(), project+"/absent"); err != nil || ok {
		t.Errorf("absent: %v %v", ok, err)
	}
}

// TestDistributionSide covers what goes through the oci adapter: tag
// resolution and usage snapshots.
func TestDistributionSide(t *testing.T) {
	setup(t)
	a := adapter(t, fixture.writer)
	d := push(t, "dist", "dist", "v1")
	got, err := a.ResolveTag(t.Context(), project+"/dist", "v1")
	if err != nil || string(got) != d.Digest.String() {
		t.Fatalf("resolve: %v %v", got, err)
	}
	if _, err := a.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	payload := []byte(`{"snapshot":true}`)
	if _, err := a.PushArtifact(t.Context(), project+"/usage", "kind", core.UsageSnapshotArtifactType, payload); err != nil {
		t.Fatalf("push snapshot: %v", err)
	}
	back, _, err := a.FetchArtifact(t.Context(), project+"/usage", "kind", core.UsageSnapshotArtifactType, 1<<20)
	if err != nil || !bytes.Equal(back, payload) {
		t.Fatalf("fetch snapshot: %q %v", back, err)
	}
}
