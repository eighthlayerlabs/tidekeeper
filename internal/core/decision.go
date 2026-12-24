package core

// Decision is the final outcome for one manifest in a plan.
type Decision string

// Decisions, from spec 5.8 and ADR 0008.
const (
	DecisionKeep             Decision = "keep"
	DecisionDelete           Decision = "delete"
	DecisionUntag            Decision = "untag"
	DecisionBlockedInUse     Decision = "blocked-in-use"
	DecisionUnknownUsage     Decision = "unknown-usage"
	DecisionProtected        Decision = "protected"
	DecisionSkippedSafeguard Decision = "skipped-safeguard"
	DecisionSkippedUnsupport Decision = "skipped-unsupported"
)

// Removes reports whether the decision removes data from the registry.
func (d Decision) Removes() bool { return d == DecisionDelete || d == DecisionUntag }

// Reason explains a decision. Kind is one of "rule", "default", "protection",
// "usage", "safeguard" or "capability"; Ref names the rule, protection,
// safeguard or missing capability.
type Reason struct {
	Kind    string `json:"kind"`
	Ref     string `json:"ref"`
	Message string `json:"message,omitempty"`
}

// Vote is one rule's opinion about a manifest, kept for explainability.
type Vote struct {
	Rule   string `json:"rule"`
	Action string `json:"action"`
}

// UsageRef locates a workload that uses an image.
type UsageRef struct {
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace,omitempty"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Container string `json:"container,omitempty"`
}
