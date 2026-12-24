package main

import (
	"strings"
	"testing"
)

func TestConfigReference(t *testing.T) {
	out, err := configReference("../../schema/config.v1.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## File", "| `registries` | list of [`registry`](#registry) | yes |", "## `selector`", "### `limits`", "| `version` | integer | yes |"} {
		if !strings.Contains(out, want) {
			t.Errorf("config reference lacks %q", want)
		}
	}
	if _, err := configReference("missing.json"); err == nil {
		t.Error("missing schema accepted")
	}
}

func TestCLIReference(t *testing.T) {
	out := cliReference()
	for _, want := range []string{"## `plan`", "-registry string", "## `health`", "## `init` (`tidekeeper-init`)", "-answers string", "TIDEKEEPER_APPLY"} {
		if !strings.Contains(out, want) {
			t.Errorf("cli reference lacks %q", want)
		}
	}
}
