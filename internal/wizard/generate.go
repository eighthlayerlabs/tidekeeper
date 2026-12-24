package wizard

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// Build turns answers into a configuration file.
func Build(a Answers) (config.File, error) {
	p, ok := spec.Lookup(a.Provider)
	if !ok {
		return config.File{}, fmt.Errorf("unknown provider %q (known: %s)", a.Provider, strings.Join(spec.Names(), ", "))
	}
	if len(a.Registries) == 0 {
		return config.File{}, errors.New("at least one registry is needed")
	}
	f := config.File{Version: 1, Provider: a.Provider, Schedule: a.Schedule}
	var names []string
	for _, c := range a.Clusters {
		f.Clusters = append(f.Clusters, config.Cluster{Name: c.Name, InCluster: c.InCluster})
		names = append(names, c.Name)
	}
	if len(names) == 0 && strings.TrimSpace(a.Unmonitored) == "" {
		return config.File{}, errors.New("no cluster declared: name the clusters that use these images, or give a reason to accept unmonitored consumers")
	}
	f.Defaults.Safeguards = safeguards(a.Safeguards)
	for i, r := range a.Registries {
		reg, err := buildRegistry(p, r, names, a.Unmonitored)
		if err != nil {
			return config.File{}, fmt.Errorf("registry %d (%s): %w", i+1, r.Name, err)
		}
		f.Registries = append(f.Registries, reg)
	}
	return f, nil
}

func safeguards(s Safeguards) *config.SafeguardsSpec {
	if s == (Safeguards{}) {
		return nil
	}
	out := &config.SafeguardsSpec{}
	if s.MinKeep > 0 {
		out.MinKeep = &s.MinKeep
	}
	if s.MinAge != "" {
		out.MinAge = &s.MinAge
	}
	if s.MaxDeletePercent > 0 {
		out.MaxDeletePercent = &s.MaxDeletePercent
	}
	return out
}

func buildRegistry(p *spec.Provider, r Registry, clusters []string, unmonitored string) (config.Registry, error) {
	auth, err := authRef(r.Auth)
	if err != nil {
		return config.Registry{}, err
	}
	reg := config.Registry{Name: r.Name, Endpoint: r.Endpoint, AuthRef: auth}
	if len(clusters) > 0 {
		reg.UsageSources = []config.UsageSourceRef{{Kubernetes: &config.KubernetesSource{Clusters: clusters}}}
	}
	if strings.TrimSpace(unmonitored) != "" {
		reg.AcknowledgeUnmonitoredClusters = &config.Acknowledgement{Reason: unmonitored}
	}
	if len(r.Repositories) > 0 {
		reg.Discovery = &config.Discovery{Repositories: r.Repositories}
	}
	if r.Transport.CAFile != "" {
		reg.Transport = &config.Transport{CAFile: r.Transport.CAFile}
	}
	rules, err := buildRules(p, r.Keep, r.Delete)
	if err != nil {
		return config.Registry{}, err
	}
	reg.Rules = &rules
	return reg, nil
}

func authRef(a Auth) (config.AuthRef, error) {
	ref := config.AuthRef{AuthType: a.Type, Params: a.Params}
	for role, where := range a.Secrets {
		kind, v, ok := strings.Cut(where, ":")
		switch {
		case ok && kind == "env" && v != "":
			ref.SecretRefs = withRef(ref.SecretRefs, role, config.SecretRef{Env: v})
		case ok && kind == "file" && v != "":
			ref.SecretRefs = withRef(ref.SecretRefs, role, config.SecretRef{File: v})
		default:
			return ref, fmt.Errorf("secret %s: want env:NAME or file:/path, got %q (secret values are never written)", role, where)
		}
	}
	if a.DiscouragedReason != "" {
		ref.AllowDiscouragedAuth = &config.Acknowledgement{Reason: a.DiscouragedReason}
	}
	return ref, nil
}

func withRef(m map[string]config.SecretRef, k string, v config.SecretRef) map[string]config.SecretRef {
	if m == nil {
		m = map[string]config.SecretRef{}
	}
	m[k] = v
	return m
}

// buildRules translates the plain-terms intent into rules. Keep rules win
// over delete rules (ADR 0008), so "keep the 10 newest, delete older than
// 30 days" keeps the 10 newest whatever their age.
func buildRules(p *spec.Provider, k Keep, d Delete) ([]policy.RuleSpec, error) {
	var rules []policy.RuleSpec
	if d.OlderThanDays > 0 {
		rules = append(rules, policy.RuleSpec{ID: "old", Delete: &policy.SelectorSpec{OlderThanDays: ptr(d.OlderThanDays)}})
	}
	if d.NotPulledSinceDays > 0 {
		if !p.Capabilities.LastPulled {
			return nil, fmt.Errorf("provider %s does not record when an image was last pulled", p.Name)
		}
		rules = append(rules, policy.RuleSpec{ID: "unpulled", Delete: &policy.SelectorSpec{NotPulledSinceDays: ptr(d.NotPulledSinceDays)}})
	}
	if d.Untagged {
		rules = append(rules, policy.RuleSpec{ID: "untagged", Delete: &policy.SelectorSpec{Untagged: true}})
	}
	if len(rules) == 0 {
		return nil, errors.New("nothing may be deleted: give an age, a pull age, or untagged images")
	}
	if k.Newest > 0 {
		rules = append(rules, policy.RuleSpec{ID: "newest", Keep: &policy.SelectorSpec{KeepLast: ptr(k.Newest)}})
	}
	if len(k.Tags) > 0 {
		rules = append(rules, policy.RuleSpec{ID: "tags", Keep: &policy.SelectorSpec{Tags: k.Tags}})
	}
	for i, pre := range k.Prefixes {
		rules = append(rules, policy.RuleSpec{ID: fmt.Sprintf("prefix-%d", i+1), Keep: &policy.SelectorSpec{TagPrefix: pre}})
	}
	if k.SemverPerMajor > 0 {
		rules = append(rules, policy.RuleSpec{ID: "semver", Keep: &policy.SelectorSpec{SemverKeep: &policy.SemverSpec{PerMajor: k.SemverPerMajor}}})
	}
	return rules, nil
}

func ptr[T any](v T) *T { return &v }

// Render writes the configuration as YAML with a header.
func Render(f config.File) ([]byte, error) {
	raw, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	block(&doc)
	var b bytes.Buffer
	b.WriteString("# Generated by tidekeeper-init. Review it, then run `validate` and `plan`.\n" +
		"# Secrets are referenced (env or file), never written here.\n")
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return nil, err
	}
	return b.Bytes(), enc.Close()
}

// block clears the JSON flow style so the YAML reads naturally.
func block(n *yaml.Node) {
	n.Style = 0
	for _, c := range n.Content {
		block(c)
	}
}

// Validate checks a rendered configuration with phases 1-4, written next
// to its destination so relative paths resolve the same. Secret
// references count as present: the wizard never sees their values.
func Validate(f config.File, rendered []byte, dest string) (validate.Report, error) {
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".tidekeeper-init-*.yaml")
	if err != nil {
		return validate.Report{}, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(rendered); err != nil {
		_ = tmp.Close()
		return validate.Report{}, err
	}
	if err := tmp.Close(); err != nil {
		return validate.Report{}, err
	}
	envs, files := references(f)
	res := validate.Run(validate.Options{
		Path: tmp.Name(), Providers: spec.Names(),
		LookupEnv: func(k string) (string, bool) {
			if slices.Contains(envs, k) {
				return "set-by-the-operator", true
			}
			return "", false
		},
		Stat: func(p string) (os.FileInfo, error) {
			if fi, err := os.Stat(p); err == nil {
				return fi, nil
			}
			if slices.ContainsFunc(files, func(f string) bool { return f == p || filepath.Base(f) == filepath.Base(p) }) {
				return placeholderFile(filepath.Base(p)), nil
			}
			return nil, fs.ErrNotExist
		},
	})
	return res.Report, nil
}

// references lists the environment variables and files the configuration
// expects the operator to provide (secrets, CA bundles).
func references(f config.File) ([]string, []string) {
	var envs, files []string
	for _, r := range f.Registries {
		if r.Transport != nil && r.Transport.CAFile != "" {
			files = append(files, r.Transport.CAFile)
		}
		for _, ref := range r.AuthRef.SecretRefs {
			if ref.Env != "" {
				envs = append(envs, ref.Env)
			}
			if ref.File != "" {
				files = append(files, ref.File)
			}
		}
	}
	return envs, files
}

// placeholderFile stands for a secret file the operator will mount.
type placeholderFile string

func (p placeholderFile) Name() string     { return string(p) }
func (placeholderFile) Size() int64        { return 1 }
func (placeholderFile) Mode() fs.FileMode  { return 0o600 }
func (placeholderFile) ModTime() time.Time { return time.Time{} }
func (placeholderFile) IsDir() bool        { return false }
func (placeholderFile) Sys() any           { return nil }

// Failed returns the failing checks of phases 1-4.
func Failed(r validate.Report) []validate.Check {
	var out []validate.Check
	for _, ph := range r.Phases {
		if ph.Number > 4 {
			continue
		}
		for _, c := range ph.Checks {
			if c.Status == validate.StatusFail {
				out = append(out, c)
			}
		}
	}
	return out
}
