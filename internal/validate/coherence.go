package validate

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

// phaseCoherence checks that the run can do what was asked (spec 5.9 phase 5):
// apply authorization and writable outputs.
func phaseCoherence(st *state, c *collector) {
	checkApplyKeys(st, c)
	checkScheduleSource(st, c)
	for _, out := range st.opts.OutputFiles {
		checkWritable(out, c)
	}
}

// checkApplyKeys reports how the two apply keys combine per registry (ADR 0010).
func checkApplyKeys(st *state, c *collector) {
	allowed := 0
	for i := range st.file.Registries {
		r := &st.file.Registries[i]
		if st.opts.Registry != "" && r.Name != st.opts.Registry {
			continue
		}
		eff, err := config.Resolve(st.file, r, "", config.Settings{})
		if err != nil || *eff.Settings.DryRun {
			continue
		}
		allowed++
		at := fmt.Sprintf("registries[%d].dryRun", i)
		if st.opts.Apply {
			c.ok("apply-keys", at, "both apply keys present: deletions authorized for "+r.Name)
		} else {
			c.ok("apply-keys", at, "policy allows deletion in "+r.Name+" but the deployment key (--apply / TIDEKEEPER_APPLY) is not set: plan only")
		}
	}
	if st.opts.Apply && allowed == 0 {
		c.warn("apply-keys", "", "--apply was requested but every registry keeps dryRun: true; nothing would be deleted")
	}
}

// EnvWorkload names the Kubernetes workload kind the chart runs tidekeeper as.
const EnvWorkload = "TIDEKEEPER_WORKLOAD"

// checkScheduleSource: a CronJob's schedule lives in the chart; a schedule
// in the file too would be a second source of truth (ADR 0006).
func checkScheduleSource(st *state, c *collector) {
	if st.file.Schedule == "" || st.opts.LookupEnv == nil {
		return
	}
	if kind, _ := st.opts.LookupEnv(EnvWorkload); kind == "cronjob" {
		c.fail("schedule", "schedule", "running as a CronJob: the schedule lives in the chart values; remove schedule from the configuration")
	}
}

// checkWritable verifies the output directory accepts new files, without
// touching the target file itself.
func checkWritable(file string, c *collector) {
	dir := filepath.Dir(file)
	tmp, err := os.CreateTemp(dir, ".tidekeeper-write-check-*")
	if err != nil {
		c.fail("output", "", fmt.Sprintf("cannot write to %s: %v", dir, err))
		return
	}
	name := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(name)
	c.ok("output", "", "output directory "+dir+" is writable")
}
