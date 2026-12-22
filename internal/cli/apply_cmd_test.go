package cli

import (
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
)

func TestApplyExitCode(t *testing.T) {
	rep := func(interrupted bool, statuses ...string) apply.Report {
		r := apply.Report{Interrupted: interrupted}
		for _, s := range statuses {
			r.Registries = append(r.Registries, apply.RegistryReport{Status: s})
		}
		return r
	}
	tests := []struct {
		r    apply.Report
		want int
	}{
		{rep(false, apply.StatusApplied, apply.StatusNothingToDo, apply.StatusNotAuthorized), ExitOK},
		{rep(false, apply.StatusApplied, apply.StatusLocked), ExitOK},
		{rep(false, apply.StatusLocked, apply.StatusLocked), ExitLocked},
		{rep(false, apply.StatusApplied, apply.StatusFailed), ExitPartial},
		{rep(false, apply.StatusFailed, apply.StatusLocked), ExitApply},
		{rep(false, apply.StatusFailed), ExitApply},
		{rep(true, apply.StatusInterrupted, apply.StatusApplied), ExitInterrupted},
	}
	for i, tt := range tests {
		if got := applyExitCode(tt.r); got != tt.want {
			t.Errorf("%d: got %d want %d", i, got, tt.want)
		}
	}
}
