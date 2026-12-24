// Package wizard is the configuration assistant behind `tidekeeper-init`
// (and `tidekeeper init` in the all-in-one binary). It asks for the
// provider, registries, repositories, retention intent in plain terms,
// safeguards, clusters and authentication; shows the setup steps of the
// chosen authType from the same files as docs/auth; validates the result
// with phases 1-4 before writing it. Answer files drive the same path
// without a terminal (tests, automation). Standard library only besides
// the config parser: nothing here is linked into the runtime binaries
// (spec 5.12, P16).
package wizard

import (
	"bytes"
	"fmt"
	"os"

	"go.yaml.in/yaml/v3"
)

// Answers is everything the wizard asks; an answer file has this shape.
type Answers struct {
	Provider   string     `yaml:"provider"`
	Registries []Registry `yaml:"registries"`
	// Clusters whose workloads protect images in use; without any, the
	// acknowledgement below is required.
	Clusters []Cluster `yaml:"clusters,omitempty"`
	// Unmonitored is the reason to accept consumers outside the declared
	// clusters (acknowledgeUnmonitoredClusters).
	Unmonitored string     `yaml:"unmonitoredReason,omitempty"`
	Safeguards  Safeguards `yaml:"safeguards,omitempty"`
	// Schedule for `run --schedule`; empty for a Kubernetes CronJob.
	Schedule string `yaml:"schedule,omitempty"`
}

// Registry is one registry.
type Registry struct {
	Name     string `yaml:"name"`
	Endpoint string `yaml:"endpoint"`
	Auth     Auth   `yaml:"auth"`
	// Repositories to manage; required by providers without a catalog.
	Repositories []string  `yaml:"repositories,omitempty"`
	Keep         Keep      `yaml:"keep,omitempty"`
	Delete       Delete    `yaml:"delete,omitempty"`
	Transport    Transport `yaml:"transport,omitempty"`
}

// Auth names the authentication; secrets are referenced, never given.
type Auth struct {
	Type   string            `yaml:"type"`
	Params map[string]string `yaml:"params,omitempty"`
	// Secrets maps each secret role to an environment variable ("env:NAME")
	// or a file ("file:/path").
	Secrets map[string]string `yaml:"secrets,omitempty"`
	// DiscouragedReason accepts a discouraged authType.
	DiscouragedReason string `yaml:"discouragedReason,omitempty"`
}

// Keep is what to keep, in plain terms.
type Keep struct {
	Newest         int      `yaml:"newest,omitempty"`         // the N most recent images
	Tags           []string `yaml:"tags,omitempty"`           // these exact tags
	Prefixes       []string `yaml:"prefixes,omitempty"`       // tags starting with
	SemverPerMajor int      `yaml:"semverPerMajor,omitempty"` // the N newest versions of each major
}

// Delete is what may go.
type Delete struct {
	OlderThanDays      int  `yaml:"olderThanDays,omitempty"`
	Untagged           bool `yaml:"untagged,omitempty"`
	NotPulledSinceDays int  `yaml:"notPulledSinceDays,omitempty"`
}

// Transport is for self-hosted registries only.
type Transport struct {
	CAFile string `yaml:"caFile,omitempty"`
}

// Cluster is an allowlisted Kubernetes cluster.
type Cluster struct {
	Name string `yaml:"name"`
	// InCluster reads the cluster tidekeeper runs in (the usual case).
	InCluster bool `yaml:"inCluster,omitempty"`
}

// Safeguards bound every run.
type Safeguards struct {
	MinKeep          int     `yaml:"minKeep,omitempty"`
	MinAge           string  `yaml:"minAge,omitempty"`
	MaxDeletePercent float64 `yaml:"maxDeletePercent,omitempty"`
}

// LoadAnswers reads an answer file, rejecting unknown fields.
func LoadAnswers(path string) (Answers, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- the operator's answer file (-answers)
	if err != nil {
		return Answers{}, err
	}
	var a Answers
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&a); err != nil {
		return Answers{}, fmt.Errorf("answer file %s: %w", path, err)
	}
	return a, nil
}
