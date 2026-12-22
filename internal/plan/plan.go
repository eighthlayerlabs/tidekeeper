// Package plan assembles per-repository decisions into a deterministic,
// hashable plan for one configuration file (spec 5.8, ADR 0010, 0017).
package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/decision"
)

// SchemaVersion of the plan document.
const SchemaVersion = 1

// Disclaimer is embedded in every plan and report (ADR 0031).
const Disclaimer = "tidekeeper is provided \"AS IS\", without warranties or conditions of any kind " +
	"(Apache License 2.0, sections 7 and 8). Always review a plan before applying it."

// Registry statuses.
const (
	StatusOK      = "ok"
	StatusBlocked = "blocked"
	StatusFailed  = "failed"
)

// Plan is the decision for every registry of a configuration file. It holds no
// wall-clock timestamp other than ReferenceTime, so identical inputs produce
// byte-identical plans.
type Plan struct {
	SchemaVersion int          `json:"schemaVersion"`
	GeneratedBy   GeneratedBy  `json:"generatedBy"`
	Provider      string       `json:"provider"`
	ReferenceTime time.Time    `json:"referenceTime"`
	ConfigHash    string       `json:"configHash"`
	Mode          string       `json:"mode"`
	Disclaimer    string       `json:"disclaimer"`
	Registries    []Registry   `json:"registries"`
	Summary       GlobalTotals `json:"summary"`
	Warnings      []Warning    `json:"warnings,omitempty"`
	PlanHash      string       `json:"planHash"`
}

// GeneratedBy identifies the binary that computed the plan.
type GeneratedBy struct {
	Binary  string `json:"binary"`
	Version string `json:"version"`
}

// Registry is the plan of one registry.
type Registry struct {
	Name         string           `json:"name"`
	Endpoint     string           `json:"endpoint"`
	Status       string           `json:"status"`
	Reason       *core.Reason     `json:"reason,omitempty"`
	Apply        Authorization    `json:"apply"`
	Repositories []Repository     `json:"repositories"`
	Summary      decision.Summary `json:"summary"`
	Warnings     []Warning        `json:"warnings,omitempty"`
}

// Authorization records the two apply keys (ADR 0010) and anything else
// that blocks apply for the registry (failed or skipped preflight).
type Authorization struct {
	Authorized  bool     `json:"authorized"`
	MissingKeys []string `json:"missingKeys,omitempty"`
	BlockedBy   []string `json:"blockedBy,omitempty"`
}

// Missing apply keys.
const (
	KeyConfig     = "config: dryRun is not false for this registry"
	KeyDeployment = "deployment: --apply / TIDEKEEPER_APPLY=true not set"
)

// Repository is a repository plan plus its effective configuration.
type Repository struct {
	decision.RepoPlan
	DryRun          bool                    `json:"dryRun"`
	EffectiveConfig map[string]config.Value `json:"effectiveConfig"`
}

// GlobalTotals summarise the whole plan.
type GlobalTotals struct {
	Registries   int                   `json:"registries"`
	Failed       int                   `json:"failed"`
	Blocked      int                   `json:"blocked"`
	ByDecision   map[core.Decision]int `json:"byDecision"`
	ReclaimBytes int64                 `json:"reclaimBytes"`
}

// Warning is a non-fatal notice; Path locates it in the configuration when relevant.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

// Hash returns the SHA-256 of the plan's canonical JSON with PlanHash empty.
func Hash(p Plan) (string, error) {
	p.PlanHash = ""
	b, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("hash plan: %w", err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// HashJSON returns the SHA-256 of any value's canonical JSON (used for the config hash).
func HashJSON(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("hash: %w", err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
