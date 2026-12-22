package validate

import (
	"path/filepath"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
)

// exampleEnv mirrors what `make validate-config` exports.
var exampleEnv = map[string]string{"REGISTRY_PASSWORD": "dummy-password", "REGISTRY_TOKEN": "dummy-token", "AZURE_CLIENT_SECRET": "dummy-secret"}

func runExample(t *testing.T, f string) Result {
	t.Helper()
	return Run(Options{Path: f, Providers: spec.Names(), LookupEnv: func(k string) (string, bool) { v, ok := exampleEnv[k]; return v, ok }})
}

func TestExamplesValid(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*/valid/*.yaml")
	uc, _ := filepath.Glob("../../examples/use-cases/*.yaml")
	files = append(files, uc...)
	if len(files) < 20 {
		t.Fatalf("expected the example set, got %d", len(files))
	}
	for _, f := range files {
		t.Run(f[len("../../examples/"):], func(t *testing.T) {
			if res := runExample(t, f); res.Report.ExitCode != 0 {
				t.Fatalf("exit %d: %+v", res.Report.ExitCode, failures(res.Report))
			}
		})
	}
}

func TestExamplesInvalid(t *testing.T) {
	files, _ := filepath.Glob("../../examples/*/invalid/*.yaml")
	for _, f := range files {
		t.Run(f[len("../../examples/"):], func(t *testing.T) {
			want := readExpectation(t, f)
			res := runExample(t, f)
			if res.Report.ExitCode != want.exit || !hasFailure(res.Report, want.path, want.message) {
				t.Fatalf("exit %d (want %d), failures %+v", res.Report.ExitCode, want.exit, failures(res.Report))
			}
		})
	}
}
