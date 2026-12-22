package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{name: "no args is a usage error", args: nil, wantCode: ExitUsage, wantStderr: "Usage:"},
		{name: "unknown subcommand", args: []string{"frobnicate"}, wantCode: ExitUsage, wantStderr: "not yet implemented"},
		{name: "help goes to stdout", args: []string{"--help"}, wantCode: ExitOK, wantStdout: "AS IS"},
		{name: "version", args: []string{"version"}, wantCode: ExitOK, wantStdout: `"version"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			code := Run(Binary{Name: "tidekeeper-test", Providers: []string{"oci"}}, tt.args, &out, &errb)
			if code != tt.wantCode {
				t.Fatalf("code = %d, want %d", code, tt.wantCode)
			}
			if !strings.Contains(out.String(), tt.wantStdout) {
				t.Fatalf("stdout %q does not contain %q", out.String(), tt.wantStdout)
			}
			if !strings.Contains(errb.String(), tt.wantStderr) {
				t.Fatalf("stderr %q does not contain %q", errb.String(), tt.wantStderr)
			}
		})
	}
}

func TestVersionIsJSON(t *testing.T) {
	var out bytes.Buffer
	if code := Run(Binary{Name: "x"}, []string{"version"}, &out, &bytes.Buffer{}); code != ExitOK {
		t.Fatalf("code %d", code)
	}
	var v map[string]any
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatalf("version output is not JSON: %v", err)
	}
}
