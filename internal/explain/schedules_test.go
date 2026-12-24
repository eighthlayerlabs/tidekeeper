package explain

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

const rendered = `
apiVersion: batch/v1
kind: CronJob
metadata:
  name: tk-oci
  annotations: {tidekeeper.io/registries: "main,mirror", tidekeeper.io/clusters: prod}
spec: {schedule: "17 2 * * *", timeZone: Etc/UTC}
---
apiVersion: batch/v1
kind: CronJob
metadata:
  name: tk-acr
  annotations: {tidekeeper.io/registries: acr-main, tidekeeper.io/clusters: "prod,dev"}
spec: {schedule: "30 2 * * *"}
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: tk-harbor
  annotations: {tidekeeper.io/registries: harbor, tidekeeper.io/clusters: dev, tidekeeper.io/schedule: "0 9 * * 1"}
spec: {}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: unrelated}
---
apiVersion: batch/v1
kind: CronJob
metadata: {name: someone-else}
spec: {schedule: "* * * * *"}
`

func TestSchedules(t *testing.T) {
	from := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	rep, err := Schedules(strings.NewReader(rendered), from, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Runs) != 3 {
		t.Fatalf("only tidekeeper workloads: %+v", rep.Runs)
	}
	oci := rep.Runs[2]
	if oci.Name != "tk-oci" || !oci.Next[0].Equal(time.Date(2026, 12, 24, 2, 17, 0, 0, time.UTC)) || len(oci.Next) != 2 {
		t.Errorf("oci: %+v", oci)
	}
	if h := rep.Runs[1]; h.Kind != "Deployment" || h.Next[0].Weekday() != time.Monday {
		t.Errorf("deployment: %+v", h)
	}
	if len(rep.Errors) != 0 || len(rep.Warnings) != 1 || !strings.Contains(rep.Warnings[0], "tk-acr and tk-oci both read cluster prod") {
		t.Errorf("findings: %v %v", rep.Errors, rep.Warnings)
	}
	var b bytes.Buffer
	if err := RenderSchedules(&b, rep); err != nil || !strings.Contains(b.String(), "CronJob/tk-oci") {
		t.Errorf("table:\n%s", b.String())
	}

	twice := rendered + "\n---\nkind: CronJob\nmetadata: {name: tk-dup, annotations: {tidekeeper.io/registries: main}}\nspec: {schedule: \"0 12 * * *\"}\n"
	rep, _ = Schedules(strings.NewReader(twice), from, 1)
	if len(rep.Errors) != 1 || !strings.Contains(rep.Errors[0], "registry main is managed by both") {
		t.Errorf("one registry, one manager: %v", rep.Errors)
	}
	for _, bad := range []string{"kind: CronJob\nmetadata: {name: x, annotations: {tidekeeper.io/registries: r}}\nspec: {schedule: nope}\n", "kind: ConfigMap\n", ":\n- ["} {
		if _, err := Schedules(strings.NewReader(bad), from, 1); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
