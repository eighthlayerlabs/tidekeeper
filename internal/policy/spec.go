// Package policy turns declarative rules into per-manifest votes (ADR 0008).
// Every rule looks at the whole repository independently and votes keep,
// delete or nothing for each manifest; the decision package merges the votes.
package policy

// RuleSpec is one entry of `rules:` in the configuration. Exactly one of Keep,
// Delete or Strategy must be set.
type RuleSpec struct {
	ID       string         `json:"id,omitempty"`
	Keep     *SelectorSpec  `json:"keep,omitempty"`
	Delete   *SelectorSpec  `json:"delete,omitempty"`
	Strategy string         `json:"strategy,omitempty"`
	Params   map[string]any `json:"params,omitempty"`
	Comment  string         `json:"comment,omitempty"`
}

// SelectorSpec lists the criteria of a rule. All criteria set in one selector
// must hold (logical AND). Selection operators (newest, oldest, semverKeep,
// perStream, sizeQuota, duplicates) apply to the manifests that pass the filters.
type SelectorSpec struct {
	All bool `json:"all,omitempty"`

	Tags      []string `json:"tags,omitempty"`
	TagPrefix string   `json:"tagPrefix,omitempty"`
	TagSuffix string   `json:"tagSuffix,omitempty"`
	TagRegex  string   `json:"tagRegex,omitempty"`
	Untagged  bool     `json:"untagged,omitempty"`

	OlderThanDays *int   `json:"olderThanDays,omitempty"`
	OlderThan     string `json:"olderThan,omitempty"`
	AgeBy         string `json:"ageBy,omitempty"`
	CreatedBefore string `json:"createdBefore,omitempty"`
	CreatedAfter  string `json:"createdAfter,omitempty"`
	UpdatedBefore string `json:"updatedBefore,omitempty"`
	UpdatedAfter  string `json:"updatedAfter,omitempty"`

	LargerThan  string `json:"largerThan,omitempty"`
	SmallerThan string `json:"smallerThan,omitempty"`

	NotPulledSinceDays *int `json:"notPulledSinceDays,omitempty"`

	Platform    string            `json:"platform,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`

	Newest       *int   `json:"newest,omitempty"`
	Oldest       *int   `json:"oldest,omitempty"`
	KeepLast     *int   `json:"keepLast,omitempty"`
	KeepOldest   *int   `json:"keepOldest,omitempty"`
	DeleteNewest *int   `json:"deleteNewest,omitempty"`
	DeleteOldest *int   `json:"deleteOldest,omitempty"`
	OrderBy      string `json:"orderBy,omitempty"`

	SemverKeep *SemverSpec     `json:"semverKeep,omitempty"`
	PerStream  *StreamSpec     `json:"perStream,omitempty"`
	SizeQuota  string          `json:"sizeQuota,omitempty"`
	Duplicates *DuplicatesSpec `json:"duplicates,omitempty"`

	// OrphanReferrers selects referrers (signatures, SBOMs, attestations:
	// OCI subject or cosign's sha256-<hex>.sig/.att/.sbom tags) whose subject
	// is no longer in the repository. Only valid inside delete; such
	// referrers are evaluated by these rules only (ADR 0047).
	OrphanReferrers bool `json:"orphanReferrers,omitempty"`
}

// SemverSpec keeps the highest N versions per major or per major.minor.
type SemverSpec struct {
	PerMajor          int  `json:"perMajor,omitempty"`
	PerMinor          int  `json:"perMinor,omitempty"`
	IncludePrerelease bool `json:"includePrerelease,omitempty"`
}

// StreamSpec groups tags by the first capture group of Regex and selects the
// newest N manifests of each group.
type StreamSpec struct {
	Regex  string `json:"regex"`
	Newest int    `json:"newest"`
}

// DuplicatesSpec removes surplus tags from manifests that have several,
// keeping one (ADR 0009). Only valid inside `delete`.
type DuplicatesSpec struct {
	Keep string `json:"keep"` // newest | oldest
	By   string `json:"by"`   // created | updated
}
