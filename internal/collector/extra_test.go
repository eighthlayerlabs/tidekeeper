package collector

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/x/fieldpath"
)

func paths(t *testing.T, ps ...string) []fieldpath.Path {
	t.Helper()
	var out []fieldpath.Path
	for _, s := range ps {
		p, err := fieldpath.Parse(s)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func extraCluster(cron, scaled string) *fakeLister {
	l := cluster()
	l.items["/apis/argoproj.io/v1alpha1/cronworkflows"] = []string{cron}
	l.items["/apis/keda.sh/v1alpha1/scaledjobs"] = []string{scaled}
	return l
}

const (
	cronWF = `{"metadata":{"name":"report","namespace":"ops"},"spec":{"workflowSpec":{"templates":[
	  {"name":"main","steps":[]},{"name":"build","container":{"image":"` + reg + `/team/web:v2"}}]}}}`
	scaledJob = `{"metadata":{"name":"worker","namespace":"ops"},"spec":{"jobTargetRef":{"template":{"spec":{
	  "containers":[{"name":"w","image":"` + reg + `/team/web@` + d1 + `"}]}}}}}`
)

func extraOptions(t *testing.T, allowEmpty bool) []ExtraKind {
	return []ExtraKind{
		{Kind: "CronWorkflow", Group: "argoproj.io", Version: "v1alpha1", Resource: "cronworkflows", Images: paths(t, "spec.workflowSpec.templates[*].container.image"), AllowEmpty: allowEmpty},
		{Kind: "ScaledJob", Group: "keda.sh", Version: "v1alpha1", Resource: "scaledjobs", PodSpecs: paths(t, "spec.jobTargetRef.template.spec")},
	}
}

func collectExtra(t *testing.T, l *fakeLister, extra []ExtraKind) (map[string]string, error) {
	t.Helper()
	s, err := Collect(context.Background(), Options{
		Cluster: "kind", Client: l, Resolver: resolver(), Now: time.Now(), Extra: extra,
		Relevant: func(r string) bool { return r == reg },
	})
	return uses(s), err
}

func TestExtraWorkloadKinds(t *testing.T) {
	got, err := collectExtra(t, extraCluster(cronWF, scaledJob), extraOptions(t, false))
	if err != nil {
		t.Fatal(err)
	}
	if got["CronWorkflow/report/"] != "team/web@2" || got["ScaledJob/worker/w"] != "team/web@1" {
		t.Fatalf("%v", got)
	}
}

func TestExtraWorkloadKindsFailClosed(t *testing.T) {
	noImage := `{"metadata":{"name":"empty","namespace":"ops"},"spec":{"workflowSpec":{"templates":[{"name":"main","steps":[]}]}}}`
	tests := map[string]struct {
		cron, scaled string
		allowEmpty   bool
		ok           bool
	}{
		"object without image":        {noImage, scaledJob, false, false},
		"object without image, allow": {noImage, scaledJob, true, true},
		"image is not a string":       {strings.Replace(cronWF, `"`+reg+`/team/web:v2"`, `42`, 1), scaledJob, false, false},
		"pod spec without containers": {cronWF, strings.Replace(scaledJob, `"containers"`, `"initOnly"`, 1), false, false},
		"no name":                     {`{"metadata":{},"spec":{}}`, scaledJob, false, false},
		"invalid json":                {`{`, scaledJob, false, false},
	}
	for name, tt := range tests {
		_, err := collectExtra(t, extraCluster(tt.cron, tt.scaled), extraOptions(t, tt.allowEmpty))
		if (err == nil) != tt.ok {
			t.Errorf("%s: err=%v", name, err)
		}
	}
	l := cluster()
	l.fail = map[string]error{"/apis/argoproj.io/v1alpha1/cronworkflows": context.DeadlineExceeded}
	if _, err := collectExtra(t, l, extraOptions(t, false)); err == nil {
		t.Fatal("a missing CRD or permission must fail the collection")
	}
}

func TestExtraKindAPIPath(t *testing.T) {
	if p := (ExtraKind{Version: "v1", Resource: "podtemplates"}).APIPath(); p != "/api/v1/podtemplates" {
		t.Fatal(p)
	}
}
