// Package decision turns rule votes, usage and safeguards into the final,
// explainable decision for every manifest of a repository (ADR 0008):
// scope -> votes -> merge -> hard protections -> safeguards.
package decision

import (
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/policy"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// Settings is the effective configuration of one repository.
type Settings struct {
	Rules               []policy.Rule
	ProtectInUse        bool
	ProtectedTags       []string // glob patterns (path.Match)
	ProtectedReferences []string // digests or tags of this repository
	ProtectRepository   bool     // a protectedReferences entry names the whole repository
	UntagSurplusTags    bool
	ArtifactTypes       []string // non-image media/artifact types opted in
	SelfDigests         []core.Digest
	Safeguards          Safeguards
}

// Safeguards stop deletions; they never add any (ADR 0023).
type Safeguards struct {
	MinKeep          int
	MinAge           time.Duration
	MaxDeletePercent float64 // 0..100; 100 disables
	ProtectLastN     int     // protectLastNDigestsPerRepository
}

// Input is everything needed to decide one repository.
type Input struct {
	Registry   string // registry host, used to match usage
	Repository string
	Manifests  []core.Manifest
	Settings   Settings
	Usage      *usage.Index
	Now        time.Time
}

// Item is the decision for one manifest, ready for the report.
type Item struct {
	Digest    core.Digest `json:"digest"`
	Tags      []string    `json:"tags"`
	MediaType string      `json:"mediaType,omitempty"`
	// Subject is the manifest a referrer (signature, SBOM, attestation)
	// points to; empty for anything else.
	Subject   core.Digest     `json:"subject,omitempty"`
	Created   time.Time       `json:"created"`
	Updated   time.Time       `json:"updated"`
	SizeBytes int64           `json:"sizeBytes"`
	Decision  core.Decision   `json:"decision"`
	UntagTags []string        `json:"untagTags,omitempty"`
	Reason    core.Reason     `json:"reason"`
	Votes     []core.Vote     `json:"votes,omitempty"`
	Usage     []core.UsageRef `json:"usage,omitempty"`
}

// Summary counts decisions and the space a plan would reclaim.
type Summary struct {
	Total          int                   `json:"total"`
	ByDecision     map[core.Decision]int `json:"byDecision"`
	ReclaimBytes   int64                 `json:"reclaimBytes"`
	ReclaimIsBound bool                  `json:"reclaimIsUpperBound"`
}

// RepoPlan is the decision for one repository.
type RepoPlan struct {
	Name    string       `json:"name"`
	Blocked *core.Reason `json:"blocked,omitempty"`
	Items   []Item       `json:"items"`
	Summary Summary      `json:"summary"`
}

// work carries a manifest through the pipeline.
type work struct {
	m    core.Manifest
	item Item
}

func (w *work) set(d core.Decision, r core.Reason) {
	w.item.Decision, w.item.Reason = d, r
	if d != core.DecisionUntag {
		w.item.UntagTags = nil
	}
}

func (w *work) removes() bool { return w.item.Decision.Removes() }
