//go:build chart

// Chart tests that need the Go validator (ADR 0026): every configuration
// the chart renders from charts/tidekeeper/ci passes validation phases 1-4,
// and every case in test/fixtures/conflicts fails both in the Go validator
// and in `helm template`. Run with `make test-chart`.
package chart_test

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

const chart = "../../charts/tidekeeper"

func helmTemplate(t *testing.T, values string) (string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	cmd := exec.Command("helm", "template", "t", chart, "-f", values)
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil {
		return errb.String(), err
	}
	return out.String(), nil
}

// anything pretends every secret reference is provided by the operator.
type anything string

func (a anything) Name() string     { return string(a) }
func (anything) Size() int64        { return 1 }
func (anything) Mode() fs.FileMode  { return 0o400 }
func (anything) ModTime() time.Time { return time.Time{} }
func (anything) IsDir() bool        { return false }
func (anything) Sys() any           { return nil }

func validateFile(path string, env map[string]string) validate.Report {
	return validate.Run(validate.Options{
		Path: path, Providers: spec.Names(),
		LookupEnv: func(k string) (string, bool) {
			if v, ok := env[k]; ok {
				return v, true
			}
			return "set", !strings.HasPrefix(k, "TIDEKEEPER_")
		},
		Stat: func(p string) (os.FileInfo, error) { return anything(filepath.Base(p)), nil },
	}).Report
}

func failed(r validate.Report, upTo int) []validate.Check {
	var out []validate.Check
	for _, ph := range r.Phases {
		for _, c := range ph.Checks {
			if ph.Number <= upTo && c.Status == validate.StatusFail {
				out = append(out, c)
			}
		}
	}
	return out
}

func TestRenderedConfigsValidate(t *testing.T) {
	files, _ := filepath.Glob(chart + "/ci/*.yaml")
	if len(files) == 0 {
		t.Fatal("no ci values")
	}
	for _, values := range files {
		t.Run(filepath.Base(values), func(t *testing.T) {
			out, err := helmTemplate(t, values)
			if err != nil {
				t.Fatalf("helm template: %v\n%s", err, out)
			}
			n := 0
			dec := yaml.NewDecoder(strings.NewReader(out))
			for {
				var doc struct {
					Kind     string `yaml:"kind"`
					Metadata struct {
						Name        string            `yaml:"name"`
						Annotations map[string]string `yaml:"annotations"`
					} `yaml:"metadata"`
					Data map[string]string `yaml:"data"`
				}
				if err := dec.Decode(&doc); errors.Is(err, io.EOF) {
					break
				} else if err != nil {
					t.Fatal(err)
				}
				cfg, ok := doc.Data["config.yaml"]
				if doc.Kind != "ConfigMap" || !ok || doc.Metadata.Annotations["helm.sh/hook"] != "" {
					continue
				}
				n++
				path := filepath.Join(t.TempDir(), "config.yaml")
				if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
					t.Fatal(err)
				}
				if f := failed(validateFile(path, map[string]string{"TIDEKEEPER_WORKLOAD": "cronjob"}), 5); len(f) > 0 {
					t.Errorf("%s: rendered configuration fails validation: %+v\n%s", doc.Metadata.Name, f, cfg)
				}
			}
			if n == 0 {
				t.Error("no configuration rendered")
			}
		})
	}
}

// TestParity: the chart's static checks and the Go validator agree on
// test/fixtures/conflicts (ADR 0026).
func TestParity(t *testing.T) {
	files, _ := filepath.Glob("../fixtures/conflicts/*.yaml")
	if len(files) == 0 {
		t.Fatal("no conflict fixtures")
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			if len(failed(validateFile(f, map[string]string{"TIDEKEEPER_WORKLOAD": "cronjob"}), 5)) == 0 {
				t.Error("the Go validator accepts it")
			}
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			var cfg map[string]any
			if err := yaml.Unmarshal(raw, &cfg); err != nil {
				t.Fatal(err)
			}
			provider := cfg["provider"].(string)
			delete(cfg, "version")
			delete(cfg, "provider")
			values, _ := yaml.Marshal(map[string]any{"providers": map[string]any{provider: map[string]any{"config": cfg}}})
			vf := filepath.Join(t.TempDir(), "values.yaml")
			if err := os.WriteFile(vf, values, 0o600); err != nil {
				t.Fatal(err)
			}
			if out, err := helmTemplate(t, vf); err == nil {
				t.Errorf("helm template accepts it:\n%s", out[:min(len(out), 400)])
			}
		})
	}
}
