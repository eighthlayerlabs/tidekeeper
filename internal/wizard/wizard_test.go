package wizard

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// fixtures are the answer files of `make test-wizard`, one per provider.
func fixtures(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../../test/fixtures/wizard/*.yaml")
	if err != nil || len(files) == 0 {
		t.Fatalf("no answer fixtures: %v", err)
	}
	return files
}

// TestEveryProviderGeneratesAValidConfig is F10's acceptance: each answer
// file produces a configuration that passes validation phases 1-4.
func TestEveryProviderGeneratesAValidConfig(t *testing.T) {
	covered := map[string]bool{}
	for _, f := range fixtures(t) {
		t.Run(filepath.Base(f), func(t *testing.T) {
			a, err := LoadAnswers(f)
			if err != nil {
				t.Fatal(err)
			}
			covered[a.Provider] = true
			dir := t.TempDir()
			out, steps := filepath.Join(dir, "tidekeeper.yaml"), filepath.Join(dir, "steps.md")
			var stdout, stderr bytes.Buffer
			if code := Command("tidekeeper-init", []string{"-answers", f, "-output", out, "-steps", steps}, nil, &stdout, &stderr); code != 0 {
				t.Fatalf("exit %d: %s", code, stderr.String())
			}
			// Validate the written file with the real environment, as the
			// operator would once the secrets exist.
			envs, files := references(mustBuild(t, a))
			for _, e := range envs {
				t.Setenv(e, "x")
			}
			res := validate.Run(validate.Options{
				Path: out, Providers: spec.Names(),
				Stat: func(p string) (os.FileInfo, error) {
					for _, ff := range files {
						if ff == p {
							return placeholderFile(p), nil
						}
					}
					return os.Stat(p)
				},
			})
			if failed := Failed(res.Report); len(failed) > 0 {
				t.Fatalf("written config fails validation: %+v", failed)
			}
			guide, _ := os.ReadFile(steps)
			if !strings.Contains(string(guide), "## Minimum permissions") || !strings.Contains(string(guide), binaryName(a.Provider)+" preflight") {
				t.Errorf("steps lack the auth guide or verification:\n%s", guide)
			}
			if strings.Contains(string(guide), "\n\n\n") {
				t.Error("the steps file has consecutive blank lines (MD012)")
			}
			if !strings.Contains(stderr.String(), "AS IS") {
				t.Error("the disclaimer is shown before generating")
			}
		})
	}
	for _, p := range Providers() {
		if !covered[p] {
			t.Errorf("no answer fixture for provider %s", p)
		}
	}
}

func mustBuild(t *testing.T, a Answers) config.File {
	t.Helper()
	f, err := Build(a)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestInterview(t *testing.T) {
	script := strings.Join([]string{
		"ghcr",            // provider
		"main",            // name
		"",                // endpoint: default ghcr.io
		"",                // repositories: required, re-asked
		"example-org/web", // repositories
		"1",               // auth: static-token
		"",                // token: default env reference
		"45",              // older than
		"y",               // untagged
		"5",               // newest
		"latest,stable",   // tags
		"release-",        // prefixes
		"0",               // semver
		"n",               // another registry
		"y",               // in cluster
		"prod",            // cluster name
		"", "", "",        // safeguards: defaults
	}, "\n") + "\n"
	var out bytes.Buffer
	a, err := Interview(strings.NewReader(script), &out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	r := a.Registries[0]
	if a.Provider != "ghcr" || r.Endpoint != "ghcr.io" || r.Repositories[0] != "example-org/web" || r.Auth.Secrets["token"] != "env:TIDEKEEPER_MAIN_TOKEN" {
		t.Errorf("answers: %+v", a)
	}
	if r.Delete.OlderThanDays != 45 || !r.Delete.Untagged || r.Keep.Newest != 5 || len(r.Keep.Tags) != 2 || a.Clusters[0].Name != "prod" || a.Safeguards.MinAge != "7d" {
		t.Errorf("retention and usage: %+v %+v", r, a)
	}
	if !strings.Contains(out.String(), "at least one repository") || !strings.Contains(out.String(), "AS IS") {
		t.Errorf("transcript:\n%s", out.String())
	}
	if _, err := Interview(strings.NewReader("ghcr\n"), &out); err == nil {
		t.Error("a short script must fail")
	}
}

func TestDiscouragedAndDockerHubQuestions(t *testing.T) {
	script := "dockerhub\nhub\n\nexample/web\n2\nlegacy CI account\nci-user\n\n0\n180\nn\n0\n\n\n0\nn\nn\nimages also run on laptops\n\n\n\n"
	var out bytes.Buffer
	a, err := Interview(strings.NewReader(script), &out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	r := a.Registries[0]
	if r.Auth.Type != "basic" || r.Auth.DiscouragedReason != "legacy CI account" || r.Auth.Params["username"] != "ci-user" || r.Delete.NotPulledSinceDays != 180 {
		t.Errorf("answers: %+v", r)
	}
	if a.Unmonitored == "" || len(a.Clusters) != 0 {
		t.Errorf("unmonitored: %+v", a)
	}
}

func TestRefusals(t *testing.T) {
	base := func() Answers {
		return Answers{Provider: "oci", Clusters: []Cluster{{Name: "c", InCluster: true}}, Registries: []Registry{{
			Name: "r", Endpoint: "registry.example.com", Auth: Auth{Type: "anonymous", DiscouragedReason: "test"},
			Delete: Delete{OlderThanDays: 3},
		}}}
	}
	cases := map[string]func(*Answers){
		"unknown provider":    func(a *Answers) { a.Provider = "nope" },
		"no registry":         func(a *Answers) { a.Registries = nil },
		"no usage":            func(a *Answers) { a.Clusters = nil },
		"nothing to delete":   func(a *Answers) { a.Registries[0].Delete = Delete{} },
		"no pull dates":       func(a *Answers) { a.Registries[0].Delete.NotPulledSinceDays = 9 },
		"secret value inline": func(a *Answers) { a.Registries[0].Auth.Secrets = map[string]string{"password": "hunter2"} },
	}
	for name, mutate := range cases {
		a := base()
		mutate(&a)
		if _, err := Build(a); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Build(base()); err != nil {
		t.Fatalf("base: %v", err)
	}

	dir := t.TempDir()
	out := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(out, []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := write("w", base(), out, out+".md", false, &bytes.Buffer{}, &stderr); code == 0 || !strings.Contains(stderr.String(), "exists") {
		t.Errorf("overwrite without -force: %d %s", code, stderr.String())
	}
	invalid := base()
	invalid.Registries[0].Endpoint = "Not A Host"
	stderr.Reset()
	if code := write("w", invalid, filepath.Join(dir, "x.yaml"), filepath.Join(dir, "x.md"), false, &bytes.Buffer{}, &stderr); code != exitInvalid {
		t.Errorf("an invalid config is not written: %d %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "x.yaml")); err == nil {
		t.Error("invalid config written")
	}
	bad := filepath.Join(dir, "bad.yaml")
	_ = os.WriteFile(bad, []byte("provider: oci\nunknown: 1\n"), 0o600)
	if _, err := LoadAnswers(bad); err == nil {
		t.Error("unknown answer fields are rejected")
	}
	if code := Command("w", []string{"-nope"}, nil, &bytes.Buffer{}, &bytes.Buffer{}); code != exitUsage {
		t.Errorf("bad flag: %d", code)
	}
}

func TestEveryAuthTypeHasAGuide(t *testing.T) {
	for _, name := range spec.Names() {
		p, _ := spec.Lookup(name)
		for _, at := range p.AuthTypeNames() {
			if _, err := guide(p.Name, at); err != nil {
				t.Errorf("%s/%s: %v", p.Name, at, err)
			}
		}
	}
}

// TestSkillExamples: the answer files the agent skills show are valid
// (ADR 0032: every artifact a skill produces passes validation).
func TestSkillExamples(t *testing.T) {
	files, _ := filepath.Glob("../../skills/*/examples/*.yaml")
	if len(files) == 0 {
		t.Fatal("no skill examples")
	}
	for _, f := range files {
		dir := t.TempDir()
		var stderr bytes.Buffer
		if code := Command("tidekeeper-init", []string{"-answers", f, "-output", filepath.Join(dir, "c.yaml")}, nil, &bytes.Buffer{}, &stderr); code != 0 {
			t.Errorf("%s: exit %d: %s", f, code, stderr.String())
		}
	}
}
