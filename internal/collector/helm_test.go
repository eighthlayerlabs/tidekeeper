package collector

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// helmPayload encodes a release like Helm: base64(gzip(json)).
func helmPayload(t *testing.T, manifest string) string {
	t.Helper()
	rel, _ := json.Marshal(map[string]any{"name": "web", "manifest": manifest})
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write(rel)
	_ = zw.Close()
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func helmSecret(t *testing.T, release string, version int, manifest string) string {
	data := base64.StdEncoding.EncodeToString([]byte(helmPayload(t, manifest)))
	return `{"metadata":{"labels":{"owner":"helm","name":"` + release + `","version":"` + itoa(version) + `"}},"data":{"release":"` + data + `"}}`
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

const secretsPath = "/api/v1/namespaces/apps/secrets?labelSelector=owner%3Dhelm"

func manifest(image string) string {
	return `---
apiVersion: v1
kind: Service
metadata: {name: web}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
spec:
  template:
    spec:
      initContainers: [{name: init, image: "` + reg + `/team/init@` + d3 + `"}]
      containers: [{name: web, image: "` + image + `"}]
---
apiVersion: batch/v1
kind: CronJob
metadata: {name: nightly}
spec: {jobTemplate: {spec: {template: {spec: {containers: [{name: c, image: "` + reg + `/team/cron"}]}}}}}
`
}

func helmCollect(t *testing.T, items []string, h HelmOptions) (map[string]string, error) {
	t.Helper()
	l := &fakeLister{items: map[string][]string{secretsPath: items}}
	s, err := CollectHelm(context.Background(), Options{Cluster: "kind", Client: l, Resolver: resolver(), Now: time.Now(), Relevant: func(r string) bool { return r == reg }}, h)
	out := uses(s)
	if err == nil && (s.Source != "kind/helm" || !s.Complete) {
		t.Fatalf("snapshot %+v", s)
	}
	return out, err
}

func TestHelmRevisions(t *testing.T) {
	items := []string{
		helmSecret(t, "web", 1, manifest(reg+"/team/web@"+d1)),
		helmSecret(t, "web", 2, manifest(reg+"/team/web:v2")),
		helmSecret(t, "web", 3, manifest(reg+"/team/web:v2")),
	}
	all, err := helmCollect(t, items, HelmOptions{Namespaces: []string{"apps"}})
	if err != nil {
		t.Fatal(err)
	}
	if all["HelmRelease/web (revision 1)/web"] != "team/web@1" || all["HelmRelease/web (revision 2)/init"] != "team/init@3" || all["HelmRelease/web (revision 3)/c"] != "team/cron@3" {
		t.Fatalf("%v", all)
	}
	last2, _ := helmCollect(t, items, HelmOptions{Namespaces: []string{"apps"}, Revisions: 2})
	if _, ok := last2["HelmRelease/web (revision 1)/web"]; ok || last2["HelmRelease/web (revision 3)/web"] != "team/web@2" {
		t.Fatalf("revisions limit: %v", last2)
	}
}

func TestHelmConfigMapDriver(t *testing.T) {
	cm := `{"metadata":{"labels":{"owner":"helm","name":"web","version":"1"}},"data":{"release":"` + helmPayload(t, manifest(reg+"/team/web@"+d1)) + `"}}`
	l := &fakeLister{items: map[string][]string{"/api/v1/namespaces/apps/configmaps?labelSelector=owner%3Dhelm": {cm}}}
	s, err := CollectHelm(context.Background(), Options{Cluster: "kind", Client: l, Resolver: resolver(), Now: time.Now()}, HelmOptions{Namespaces: []string{"apps"}, Driver: "configmap"})
	if err != nil || uses(s)["HelmRelease/web (revision 1)/web"] != "team/web@1" {
		t.Fatalf("%v %v", uses(s), err)
	}
}

func TestHelmFailuresAreIncomplete(t *testing.T) {
	bad := map[string]string{
		"no labels":       `{"metadata":{},"data":{"release":"x"}}`,
		"bad secret data": `{"metadata":{"labels":{"name":"web","version":"1"}},"data":{"release":"!!"}}`,
		"bad payload":     `{"metadata":{"labels":{"name":"web","version":"1"}},"data":{"release":"` + base64.StdEncoding.EncodeToString([]byte("!!")) + `"}}`,
		"bad manifest":    helmSecret(t, "web", 1, "kind: Deployment\nspec: [\n"),
		"no template":     helmSecret(t, "web", 1, "kind: Deployment\nmetadata: {name: x}\nspec: {}\n"),
		"invalid json":    `{`,
	}
	for name, item := range bad {
		if _, err := helmCollect(t, []string{item}, HelmOptions{Namespaces: []string{"apps"}}); err == nil {
			t.Errorf("%s: must fail closed", name)
		}
	}
	l := &fakeLister{fail: map[string]error{secretsPath: context.Canceled}}
	s, err := CollectHelm(context.Background(), Options{Cluster: "kind", Client: l, Now: time.Now()}, HelmOptions{Namespaces: []string{"apps"}})
	if err == nil || s.Complete {
		t.Fatal("a forbidden namespace must fail closed")
	}
}

func TestDecodeReleaseBounds(t *testing.T) {
	// A plain (not gzipped) JSON release is accepted, as old Helm versions stored.
	plain := base64.StdEncoding.EncodeToString([]byte(`{"manifest":"kind: Service"}`))
	if m, err := decodeRelease(plain); err != nil || !strings.Contains(m, "Service") {
		t.Fatalf("%q %v", m, err)
	}
	var b bytes.Buffer
	zw := gzip.NewWriter(&b)
	_, _ = zw.Write(bytes.Repeat([]byte{' '}, maxRelease+10))
	_ = zw.Close()
	if _, err := decodeRelease(base64.StdEncoding.EncodeToString(b.Bytes())); err == nil {
		t.Fatal("oversized release (gzip bomb) must fail")
	}
}
