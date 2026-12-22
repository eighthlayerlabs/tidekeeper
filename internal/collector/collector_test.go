package collector

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

const (
	reg = "registry.example.com"
	d1  = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	d2  = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	d3  = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
	cfg = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
)

// fakeLister serves items per path; restartOnce makes the first list of
// restartPath deliver one item, then ask for a restart.
type fakeLister struct {
	items       map[string][]string
	fail        map[string]error
	restartPath string
	restarted   bool
}

func (f *fakeLister) List(_ context.Context, path string, reset func(), item func(json.RawMessage) error) error {
	if err := f.fail[path]; err != nil {
		return err
	}
	if path == f.restartPath && !f.restarted {
		f.restarted = true
		_ = item(json.RawMessage(f.items[path][0]))
		reset()
	}
	for _, it := range f.items[path] {
		if err := item(json.RawMessage(it)); err != nil {
			return err
		}
	}
	return nil
}

type fakeResolver struct {
	tags  map[string]core.Digest
	calls int
}

func (r *fakeResolver) ResolveTag(_ context.Context, registry, repo, tag string) (core.Digest, error) {
	r.calls++
	if d, ok := r.tags[registry+"/"+repo+":"+tag]; ok {
		return d, nil
	}
	return "", errors.New("tag not found")
}

func pod(name, spec, status string) string {
	return `{"metadata":{"name":"` + name + `","namespace":"web"},"spec":` + spec + `,"status":` + status + `}`
}

func templated(name, image string) string {
	return `{"metadata":{"name":"` + name + `","namespace":"web"},"spec":{"replicas":0,"template":{"spec":{"containers":[{"name":"app","image":"` + image + `"}]}}}}`
}

func cluster() *fakeLister {
	return &fakeLister{items: map[string][]string{
		"/api/v1/pods": {
			// Running: the runtime digest wins; the init and ephemeral containers count too.
			pod("running", `{"containers":[{"name":"app","image":"`+reg+`/team/web:v1"}],"initContainers":[{"name":"init","image":"`+reg+`/team/init@`+d3+`"}],"ephemeralContainers":[{"name":"debug","image":"`+reg+`/tools/debug:1"}]}`,
				`{"containerStatuses":[{"name":"app","imageID":"`+reg+`/team/web@`+d1+`"}]}`),
			// Pending, and a bare image ID (config digest): the tag is resolved.
			pod("pending", `{"containers":[{"name":"app","image":"`+reg+`/team/web:v2"}]}`, `{"containerStatuses":[{"name":"app","imageID":"`+cfg+`"}]}`),
			// Another registry: irrelevant for this configuration.
			pod("hub", `{"containers":[{"name":"app","image":"nginx:1.27"}]}`, `{}`),
		},
		"/apis/apps/v1/deployments":  {templated("scaled-to-zero", reg+"/team/web:v2")},
		"/apis/apps/v1/replicasets":  {templated("old-revision", reg+"/team/web@"+d1)},
		"/apis/apps/v1/statefulsets": {templated("db", reg+"/team/db:missing")},
		"/apis/apps/v1/daemonsets":   {},
		"/apis/batch/v1/jobs":        {},
		"/apis/batch/v1/cronjobs":    {`{"metadata":{"name":"nightly","namespace":"web"},"spec":{"suspend":true,"jobTemplate":{"spec":{"template":{"spec":{"containers":[{"name":"c","image":"` + reg + `/team/cron"}]}}}}}}`},
	}}
}

func resolver() *fakeResolver {
	return &fakeResolver{tags: map[string]core.Digest{
		reg + "/team/web:v2": d2, reg + "/tools/debug:1": d3, reg + "/team/cron:latest": d3,
	}}
}

func collect(t *testing.T, l Lister, r TagResolver) (usage.Snapshot, error) {
	t.Helper()
	return Collect(context.Background(), Options{
		Cluster: "kind", Client: l, Resolver: r, Now: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC),
		Relevant: func(r string) bool { return r == reg },
	})
}

func uses(s usage.Snapshot) map[string]string {
	out := map[string]string{}
	for _, u := range s.References {
		k := u.Workload.Kind + "/" + u.Workload.Name + "/" + u.Workload.Container
		out[k] = strings.TrimSpace(out[k] + " " + u.Repository + "@" + string(u.Digest)[7:8])
	}
	return out
}

func TestCollectEveryUsageKind(t *testing.T) {
	s, err := collect(t, cluster(), resolver())
	if err != nil || !s.Complete || s.Source != "kind" {
		t.Fatalf("%v %+v", err, s)
	}
	want := map[string]string{
		"Pod/running/app":               "team/web@1",
		"Pod/running/init":              "team/init@3",
		"Pod/running/debug":             "tools/debug@3",
		"Pod/pending/app":               "team/web@2",
		"Deployment/scaled-to-zero/app": "team/web@2",
		"ReplicaSet/old-revision/app":   "team/web@1",
		"CronJob/nightly/c":             "team/cron@3",
	}
	if got := uses(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
	if len(s.Unresolved) != 1 || s.Unresolved[0].Repository != "team/db" || s.Unresolved[0].Workload.Kind != "StatefulSet" {
		t.Fatalf("an unresolvable tag blocks its repository: %+v", s.Unresolved)
	}
}

func TestDeterministicAndCached(t *testing.T) {
	r := resolver()
	a, _ := collect(t, cluster(), r)
	calls := r.calls
	b, _ := collect(t, cluster(), resolver())
	if !reflect.DeepEqual(a, b) {
		t.Fatal("two collections of the same state differ")
	}
	if calls != 4 { // web:v2, debug:1, db:missing, cron:latest, each once
		t.Fatalf("tags are resolved once per run, got %d calls", calls)
	}
}

func TestWithoutResolverTagsStayUnresolved(t *testing.T) {
	s, err := collect(t, cluster(), nil)
	if err != nil || !s.Complete {
		t.Fatal(err)
	}
	if len(s.Unresolved) != 5 || !strings.Contains(s.Unresolved[0].Reason, "no registry access") {
		t.Fatalf("%+v", s.Unresolved)
	}
}

func TestFailuresMakeTheSnapshotIncomplete(t *testing.T) {
	for name, mutate := range map[string]func(*fakeLister){
		"list error": func(l *fakeLister) { l.fail = map[string]error{"/apis/apps/v1/daemonsets": errors.New("403")} },
		"template missing": func(l *fakeLister) {
			l.items["/apis/apps/v1/deployments"] = []string{`{"metadata":{"name":"x"},"spec":{}}`}
		},
		"cronjob template": func(l *fakeLister) {
			l.items["/apis/batch/v1/cronjobs"] = []string{`{"metadata":{"name":"x"},"spec":{}}`}
		},
		"pod without spec":    func(l *fakeLister) { l.items["/api/v1/pods"] = []string{`{"metadata":{"name":"x"}}`} },
		"container no image":  func(l *fakeLister) { l.items["/apis/batch/v1/jobs"] = []string{templated("j", "")} },
		"object without name": func(l *fakeLister) { l.items["/apis/batch/v1/jobs"] = []string{templated("", "x")} },
		"invalid JSON":        func(l *fakeLister) { l.items["/apis/apps/v1/statefulsets"] = []string{`{`} },
	} {
		l := cluster()
		mutate(l)
		s, err := collect(t, l, resolver())
		if err == nil || s.Complete {
			t.Errorf("%s: must fail closed: %v %v", name, err, s.Complete)
		}
	}
}

func TestRestartedListDiscardsPartialResults(t *testing.T) {
	l := cluster()
	l.restartPath = "/apis/apps/v1/deployments"
	s, err := collect(t, l, resolver())
	if err != nil || !l.restarted {
		t.Fatal(err)
	}
	n := 0
	for _, u := range s.References {
		if u.Workload.Kind == "Deployment" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("partial page before the restart must be discarded, got %d", n)
	}
}

func TestRuntimeDigest(t *testing.T) {
	for id, want := range map[string]string{
		reg + "/team/web@" + d1:                        d1,
		"docker-pullable://" + reg + "/team/web@" + d1: d1,
		cfg:                "",
		"":                 "",
		"docker://" + cfg:  "",
		"bad@sha256:short": "",
	} {
		got, ok := runtimeDigest(id)
		if string(got) != want || ok != (want != "") {
			t.Errorf("%q: %q %v", id, got, ok)
		}
	}
}

func TestUnparsableImageIsReported(t *testing.T) {
	l := cluster()
	l.items["/apis/batch/v1/jobs"] = []string{templated("j", "UPPER/Case:tag")}
	s, err := collect(t, l, resolver())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, u := range s.Unresolved {
		found = found || strings.HasPrefix(u.Reason, "unparsable")
	}
	if !found {
		t.Fatalf("%+v", s.Unresolved)
	}
}

func FuzzRuntimeDigest(f *testing.F) {
	f.Add(reg + "/team/web@" + d1)
	f.Add(cfg)
	f.Fuzz(func(t *testing.T, id string) {
		if d, ok := runtimeDigest(id); ok && !strings.Contains(id, string(d)) {
			t.Fatalf("digest %s not in %q", d, id)
		}
	})
}
