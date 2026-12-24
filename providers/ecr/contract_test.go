package ecr

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/ecr"

	"github.com/eighthlayerlabs/tidekeeper/internal/auth"
	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// Contract tests: the real aws-sdk-go-v2 ECR client against an awsJson1_1
// fake shaped after the ECR API reference (DescribeImages, BatchGetImage,
// BatchDeleteImage, DescribeRepositories, GetAuthorizationToken; consulted
// 2026-12-17). Not validated against the real service.

const (
	account = "123456789012"
	repo    = "team-a/api"
	target  = "AmazonEC2ContainerRegistry_V20150921."
)

func dg(c string) string { return "sha256:" + strings.Repeat(c, 64) }

var (
	v1, idx, c1, c2, orphan, sig = dg("1"), dg("2"), dg("3"), dg("4"), dg("5"), dg("6")
	t0                           = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
)

type fakeECR struct {
	mu       sync.Mutex
	images   []map[string]any
	deleted  map[string]bool
	gets     [][]string // digests per BatchGetImage
	deletes  []map[string]any
	pages    int
	failCode string
}

func epoch(t time.Time) float64 { return float64(t.Unix()) }

func (f *fakeECR) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
		awsErr(w, "UnrecognizedClientException", "The security token included in the request is invalid.")
		return
	}
	var in map[string]any
	_ = json.NewDecoder(r.Body).Decode(&in)
	op := strings.TrimPrefix(r.Header.Get("X-Amz-Target"), target)
	if op != "DescribeRepositories" && op != "GetAuthorizationToken" && in["repositoryName"] != repo {
		awsErr(w, "RepositoryNotFoundException", "The repository with name 'x' does not exist in the registry with id '"+account+"'")
		return
	}
	switch op {
	case "DescribeRepositories":
		f.describeRepositories(w, in)
	case "DescribeImages":
		f.describeImages(w, in)
	case "BatchGetImage":
		f.batchGet(w, in)
	case "BatchDeleteImage":
		f.batchDelete(w, in)
	case "GetAuthorizationToken":
		writeJSON(w, map[string]any{"authorizationData": []any{map[string]any{
			"authorizationToken": base64.StdEncoding.EncodeToString([]byte("AWS:registry-password")),
			"expiresAt":          epoch(time.Now().Add(12 * time.Hour)), "proxyEndpoint": "https://" + account + ".dkr.ecr.eu-west-1.amazonaws.com",
		}}})
	default:
		awsErr(w, "InvalidParameterException", "unknown operation "+op)
	}
}

func (f *fakeECR) describeRepositories(w http.ResponseWriter, in map[string]any) {
	if names, ok := in["repositoryNames"].([]any); ok {
		if names[0] != repo {
			awsErr(w, "RepositoryNotFoundException", "not found")
			return
		}
	}
	if in["nextToken"] == nil && in["repositoryNames"] == nil && in["maxResults"].(float64) > 1 {
		writeJSON(w, map[string]any{"repositories": []any{map[string]any{"repositoryName": repo}}, "nextToken": "p2"})
		return
	}
	writeJSON(w, map[string]any{"repositories": []any{map[string]any{"repositoryName": "web"}}})
}

func (f *fakeECR) live() []map[string]any {
	var out []map[string]any
	for _, im := range f.images {
		if !f.deleted[im["imageDigest"].(string)] {
			out = append(out, im)
		}
	}
	return out
}

// describeImages pages two images at a time, or resolves imageIds by tag.
func (f *fakeECR) describeImages(w http.ResponseWriter, in map[string]any) {
	if ids, ok := in["imageIds"].([]any); ok {
		tag := ids[0].(map[string]any)["imageTag"]
		for _, im := range f.live() {
			if tags, _ := im["imageTags"].([]string); slices.Contains(tags, tag.(string)) {
				writeJSON(w, map[string]any{"imageDetails": []any{im}})
				return
			}
		}
		awsErr(w, "ImageNotFoundException", "The image with imageId {imageTag:'x'} does not exist")
		return
	}
	filter, _ := in["filter"].(map[string]any)
	if filter["tagStatus"] != "ANY" || filter["imageStatus"] != "ANY" {
		awsErr(w, "InvalidParameterException", "tidekeeper must ask for every image")
		return
	}
	f.pages++
	live := f.live()
	off := 0
	if tok, ok := in["nextToken"].(string); ok {
		off = int(tok[0] - '0')
	}
	end := min(off+2, len(live))
	out := map[string]any{"imageDetails": live[off:end]}
	if end < len(live) {
		out["nextToken"] = string(rune('0' + end))
	}
	writeJSON(w, out)
}

func (f *fakeECR) batchGet(w http.ResponseWriter, in map[string]any) {
	var got []string
	var images []any
	for _, id := range in["imageIds"].([]any) {
		d := id.(map[string]any)["imageDigest"].(string)
		got = append(got, d)
		if d == idx {
			body, _ := json.Marshal(map[string]any{
				"schemaVersion": 2, "mediaType": "application/vnd.oci.image.index.v1+json",
				"manifests": []any{map[string]any{"digest": c1}, map[string]any{"digest": c2}},
			})
			images = append(images, map[string]any{
				"imageId": map[string]string{"imageDigest": d}, "imageManifest": string(body),
				"imageManifestMediaType": "application/vnd.oci.image.index.v1+json",
			})
		}
	}
	f.gets = append(f.gets, got)
	writeJSON(w, map[string]any{"images": images, "failures": []any{}})
}

func (f *fakeECR) batchDelete(w http.ResponseWriter, in map[string]any) {
	id := in["imageIds"].([]any)[0].(map[string]any)
	f.deletes = append(f.deletes, id)
	if f.failCode != "" {
		writeJSON(w, map[string]any{"imageIds": []any{}, "failures": []any{map[string]any{"imageId": id, "failureCode": f.failCode, "failureReason": "Requested image referenced by manifest list"}}})
		return
	}
	if tag, ok := id["imageTag"].(string); ok {
		for _, im := range f.images {
			im["imageTags"] = slices.DeleteFunc(slices.Clone(im["imageTags"].([]string)), func(t string) bool { return t == tag })
		}
		writeJSON(w, map[string]any{"imageIds": []any{id}, "failures": []any{}})
		return
	}
	d := id["imageDigest"].(string)
	if f.deleted[d] {
		writeJSON(w, map[string]any{"imageIds": []any{}, "failures": []any{map[string]any{"imageId": id, "failureCode": "ImageNotFound", "failureReason": "Requested image not found"}}})
		return
	}
	f.deleted[d] = true
	writeJSON(w, map[string]any{"imageIds": []any{id}, "failures": []any{}})
}

func awsErr(w http.ResponseWriter, code, msg string) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	w.Header().Set("X-Amzn-Errortype", code)
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]string{"__type": code, "message": msg})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/x-amz-json-1.1")
	_ = json.NewEncoder(w).Encode(v)
}

func image(d string, tags []string, mt string, pushed time.Time, pulled *time.Time) map[string]any {
	if tags == nil {
		tags = []string{}
	}
	m := map[string]any{
		"registryId": account, "repositoryName": repo, "imageDigest": d, "imageTags": tags,
		"imageSizeInBytes": 1000, "imagePushedAt": epoch(pushed), "imageManifestMediaType": mt,
		"artifactMediaType": "application/vnd.oci.image.config.v1+json", "imageStatus": "ACTIVE",
	}
	if pulled != nil {
		m["lastRecordedPullTime"] = epoch(*pulled)
	}
	return m
}

func newFake(t *testing.T) (*fakeECR, *Adapter) {
	t.Helper()
	day := 24 * time.Hour
	pulled := t0.Add(-day)
	om := "application/vnd.oci.image.manifest.v1+json"
	f := &fakeECR{deleted: map[string]bool{}, images: []map[string]any{
		image(v1, []string{"v1", "latest"}, om, t0.Add(-30*day), &pulled),
		image(idx, []string{"multi"}, "application/vnd.oci.image.index.v1+json", t0.Add(-9*day), &pulled),
		image(c1, nil, om, t0.Add(-9*day), nil),
		image(c2, nil, om, t0.Add(-9*day), nil),
		image(orphan, nil, om, t0.Add(-60*day), nil),
	}}
	s := image(sig, nil, om, t0.Add(-8*day), nil)
	s["subjectManifestDigest"], s["artifactMediaType"] = v1, "application/vnd.dev.cosign.artifact.sig.v1+json"
	f.images = append(f.images, s)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	client := ecr.New(ecr.Options{
		Region: "eu-west-1", BaseEndpoint: aws.String(srv.URL), RetryMaxAttempts: 1,
		Credentials: credentials.NewStaticCredentialsProvider("AKIDFAKE", "secret", ""),
	})
	a, err := New(Options{Endpoint: account + ".dkr.ecr.eu-west-1.amazonaws.com", API: client})
	if err != nil {
		t.Fatal(err)
	}
	return f, a
}

func TestContractListManifests(t *testing.T) {
	f, a := newFake(t)
	ms, err := a.ListManifests(t.Context(), repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 6 || f.pages != 3 {
		t.Fatalf("want 6 images over 3 pages, got %d over %d", len(ms), f.pages)
	}
	m := map[string]core.Manifest{}
	for _, x := range ms {
		m[string(x.Digest)] = x
	}
	if x := m[v1]; !slices.Equal(x.TagNames(), []string{"latest", "v1"}) || !x.Created.Equal(t0.Add(-30*24*time.Hour)) || x.LastPulled == nil || x.ArtifactType != "" {
		t.Errorf("v1: %+v", x)
	}
	ix := m[idx]
	if !slices.Equal(ix.Children, []core.Digest{core.Digest(c1), core.Digest(c2)}) || ix.LastPulled != nil || !ix.SizeIsBound {
		t.Errorf("index (children read, pull time unknown): %+v", ix)
	}
	if len(f.gets) != 1 || !slices.Equal(f.gets[0], []string{idx}) {
		t.Errorf("only index manifests are read: %v", f.gets)
	}
	if s := m[sig]; s.Subject != core.Digest(v1) || s.ArtifactType == "" || s.IsImage() {
		t.Errorf("referrer: %+v", s)
	}
	repos, err := a.ListRepositories(t.Context())
	if err != nil || !slices.Equal(repos, []string{repo, "web"}) {
		t.Errorf("repositories: %v %v", repos, err)
	}
	if _, err := a.ListManifests(t.Context(), "absent"); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent: %v", err)
	}
}

func TestContractDeleteAndUntag(t *testing.T) {
	f, a := newFake(t)
	for i, want := range []providers.Outcome{providers.Deleted, providers.NoOp} {
		if got, err := a.Delete(t.Context(), repo, core.Digest(orphan)); err != nil || got != want {
			t.Errorf("delete #%d: %v %v", i+1, got, err)
		}
	}
	if got, err := a.Untag(t.Context(), repo, "latest"); err != nil || got != providers.Untagged {
		t.Errorf("untag with another tag left: %v %v", got, err)
	}
	if _, err := a.Untag(t.Context(), repo, "v1"); !errors.Is(err, providers.ErrUnsupported) || !errors.Is(err, errLastTag) {
		t.Errorf("untagging the last tag would delete the image: %v", err)
	}
	if got, err := a.Untag(t.Context(), repo, "gone"); err != nil || got != providers.NoOp {
		t.Errorf("unknown tag: %v %v", got, err)
	}
	f.failCode = "ImageReferencedByManifestList"
	if _, err := a.Delete(t.Context(), repo, core.Digest(c1)); err == nil || !strings.Contains(err.Error(), "ImageReferencedByManifestList") {
		t.Errorf("child of an index: %v", err)
	}
	if _, err := a.Delete(t.Context(), "absent", core.Digest(v1)); !errors.Is(err, providers.ErrRepositoryNotFound) {
		t.Errorf("absent repository is an error, not a no-op: %v", err)
	}
	if _, err := a.Delete(t.Context(), repo, "v1"); err == nil {
		t.Error("a tag is never a digest")
	}
	if n := len(f.deletes); n != 4 { // the absent repository is refused before deleting
		t.Errorf("BatchDeleteImage calls: %d %v", n, f.deletes)
	}
}

func TestContractProbes(t *testing.T) {
	_, a := newFake(t)
	if _, err := a.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ok, err := a.RepositoryExists(t.Context(), repo); err != nil || !ok {
		t.Errorf("exists: %v %v", ok, err)
	}
	if ok, err := a.RepositoryExists(t.Context(), "absent"); err != nil || ok {
		t.Errorf("absent: %v %v", ok, err)
	}
	if d, err := a.ResolveTag(t.Context(), repo, "multi"); err != nil || string(d) != idx {
		t.Errorf("resolve through DescribeImages: %v %v", d, err)
	}
	if _, err := a.ResolveTag(t.Context(), repo, "never-pushed"); !errors.Is(err, providers.ErrNotFound) {
		t.Errorf("missing tag: want ErrNotFound, got %v", err)
	}
	if p, _, err := a.DeletePermission(t.Context(), repo); err != nil || p != providers.PermissionUnverifiable {
		t.Errorf("permission: %v %v", p, err)
	}
	cred, err := a.registryCredential(t.Context(), "")
	if err != nil || cred.Username != "AWS" || cred.Password != "registry-password" {
		t.Errorf("registry credential: %+v %v", cred, err)
	}
}

func TestFactory(t *testing.T) {
	env := providers.Env{Secrets: auth.NewResolver(func(k string) (string, bool) { return "x", k == "ID" || k == "KEY" }, "")}
	ep := account + ".dkr.ecr.eu-west-1.amazonaws.com"
	for _, a := range []config.AuthRef{
		{AuthType: "workload-identity"},
		{AuthType: "static-token", SecretRefs: map[string]config.SecretRef{"accessKeyId": {Env: "ID"}, "secretAccessKey": {Env: "KEY"}}},
	} {
		if _, err := Factory(&config.Registry{Name: "ecr", Endpoint: ep, AuthRef: a}, env); err != nil {
			t.Errorf("%s: %v", a.AuthType, err)
		}
	}
	for _, r := range []*config.Registry{
		{Name: "ecr", Endpoint: "example.com", AuthRef: config.AuthRef{AuthType: "workload-identity"}},
		{Name: "ecr", Endpoint: ep, AuthRef: config.AuthRef{AuthType: "static-token"}},
		{Name: "ecr", Endpoint: ep, AuthRef: config.AuthRef{AuthType: "basic"}},
	} {
		if _, err := Factory(r, env); err == nil {
			t.Errorf("%+v accepted", r)
		}
	}
	if got := sanitizeAppID("tidekeeper/1.0 (linux; amd64)"); strings.ContainsAny(got, " ();") {
		t.Errorf("app id %q", got)
	}
}

func TestReuseUntil(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		expires *time.Time
		want    time.Time
	}{
		{nil, now.Add(time.Hour)},
		{ptrTime(now.Add(12 * time.Hour)), now.Add(11 * time.Hour)},
		{ptrTime(now.Add(30 * time.Minute)), now.Add(15 * time.Minute)},
	} {
		if got := reuseUntil(now, c.expires); !got.Equal(c.want) {
			t.Errorf("%v: got %s want %s", c.expires, got, c.want)
		}
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
