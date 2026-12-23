// Package config loads tidekeeper configuration files (YAML or JSON, same
// model), applies binary defaults and resolves the effective settings of every
// repository through the hierarchy defaults -> registry -> repository -> env,
// recording where each value came from (spec 5.6).
package config

import "github.com/eighthlayerlabs/tidekeeper/internal/policy"

// SupportedVersion is the configuration schema version this binary reads.
const SupportedVersion = 1

// File is a whole configuration file for one provider instance.
type File struct {
	Version                 int              `json:"version"`
	Provider                string           `json:"provider"`
	Defaults                Settings         `json:"defaults,omitzero"`
	Limits                  Limits           `json:"limits,omitzero"`
	Clusters                []Cluster        `json:"clusters,omitempty"`
	ClustersFrom            string           `json:"clustersFrom,omitempty"`
	ExternalUsageSources    []ExternalSource `json:"externalUsageSources,omitempty"`
	MaxConcurrentRegistries *int             `json:"maxConcurrentRegistries,omitempty"`
	// PlanMaxAge rejects older reviewed plans in apply --plan-file (default 24h, ADR 0010).
	PlanMaxAge string `json:"planMaxAge,omitempty"`
	// Schedule is a cron expression used only by `run` (ADR 0006, 0041); a
	// CronJob carries its schedule in the chart instead.
	Schedule string `json:"schedule,omitempty"`
	// StrictSecretFilePermissions turns the phase-4 warning about group- or
	// world-readable secret files into an error (ADR 0030).
	StrictSecretFilePermissions bool       `json:"strictSecretFilePermissions,omitempty"`
	Registries                  []Registry `json:"registries"`
}

// Limits are global, file-level safeguards.
type Limits struct {
	MaxDeletePerRun *int `json:"maxDeletePerRun,omitempty"`
}

// Registry is one registry managed by this file.
type Registry struct {
	Name         string           `json:"name"`
	Endpoint     string           `json:"endpoint"`
	AuthRef      AuthRef          `json:"authRef"`
	UsageSources []UsageSourceRef `json:"usageSources,omitempty"`
	// AcknowledgeUnmonitoredClusters accepts that consumers of this registry
	// may exist outside the declared usage sources (spec 5.1).
	AcknowledgeUnmonitoredClusters *Acknowledgement     `json:"acknowledgeUnmonitoredClusters,omitempty"`
	ProtectedReferences            []string             `json:"protectedReferences,omitempty"`
	Repositories                   []RepositoryOverride `json:"repositories,omitempty"`
	Discovery                      *Discovery           `json:"discovery,omitempty"`
	Transport                      *Transport           `json:"transport,omitempty"`
	Preflight                      *PreflightSettings   `json:"preflight,omitempty"`
	Settings
}

// PreflightSettings tune phase 6 for one registry (spec 5.9, ADR 0013).
type PreflightSettings struct {
	// MissingRepositories is "fail" (default) or "warn" for repositories in
	// discovery.repositories that do not exist.
	MissingRepositories string `json:"missingRepositories,omitempty"`
	// RequireVerifiedDeletePermission turns "delete permission not
	// verifiable" into a failure that blocks apply.
	RequireVerifiedDeletePermission bool `json:"requireVerifiedDeletePermission,omitempty"`
}

// Discovery selects which repositories are listed. Without it the provider's
// catalog is used; registries without a catalog need an explicit list.
type Discovery struct {
	Repositories []string `json:"repositories,omitempty"`
}

// Transport tunes how self-hosted registries are reached (providers whose
// capabilities allow it).
type Transport struct {
	// CAFile is a PEM bundle trusted in addition to the system roots.
	CAFile string `json:"caFile,omitempty"`
	// PlainHTTP disables TLS. Allowed only with an acknowledgement, and only
	// for anonymous access or loopback endpoints (credentials never travel in
	// clear text over a network).
	PlainHTTP *Acknowledgement `json:"plainHTTP,omitempty"`
}

// RepositoryOverride overrides settings for repositories matching Match (an
// exact name or a path.Match glob).
type RepositoryOverride struct {
	Match string `json:"match"`
	Settings
}

// Settings are the keys that can be set at every level. Nil means "inherit".
// Lists (rules, protectedTags, artifactTypes) replace the inherited list as a whole.
type Settings struct {
	DryRun                  *bool              `json:"dryRun,omitempty"`
	ProtectInUse            *bool              `json:"protectInUse,omitempty"`
	AllowDeletingInUse      *Acknowledgement   `json:"allowDeletingInUse,omitempty"`
	AcknowledgeNoSafeguards *Acknowledgement   `json:"acknowledgeNoSafeguards,omitempty"`
	Rules                   *[]policy.RuleSpec `json:"rules,omitempty"`
	ProtectedTags           *[]string          `json:"protectedTags,omitempty"`
	UntagSurplusTags        *bool              `json:"untagSurplusTags,omitempty"`
	AllowDeleteAll          *bool              `json:"allowDeleteAll,omitempty"`
	AllowDeleteAllByTags    *bool              `json:"allowDeleteAllByTags,omitempty"`
	ArtifactTypes           *[]string          `json:"artifactTypes,omitempty"`
	Safeguards              *SafeguardsSpec    `json:"safeguards,omitempty"`
}

// SafeguardsSpec is the configuration form of the safeguards (ADR 0023).
type SafeguardsSpec struct {
	MinKeep          *int     `json:"minKeep,omitempty"`
	MinAge           *string  `json:"minAge,omitempty"`
	MaxDeletePercent *float64 `json:"maxDeletePercent,omitempty"`
	MaxDeletePerRun  *int     `json:"maxDeletePerRun,omitempty"`
	ProtectLastN     *int     `json:"protectLastNDigestsPerRepository,omitempty"`
}

// Acknowledgement records an explicit, reasoned opt-in.
type Acknowledgement struct {
	Reason string `json:"reason"`
}

// AuthRef names how to authenticate. Secret values are never inline: they are
// referenced through SecretRefs (environment variable or file).
type AuthRef struct {
	AuthType             string               `json:"authType"`
	Params               map[string]string    `json:"params,omitempty"`
	SecretRefs           map[string]SecretRef `json:"secretRefs,omitempty"`
	AllowDiscouragedAuth *Acknowledgement     `json:"allowDiscouragedAuth,omitempty"`
}

// SecretRef points to a secret without containing it.
type SecretRef struct {
	Env  string `json:"env,omitempty"`
	File string `json:"file,omitempty"`
}

// Cluster is an allowlisted Kubernetes cluster (ADR 0003, 0005).
type Cluster struct {
	Name      string  `json:"name"`
	Endpoint  string  `json:"endpoint,omitempty"`
	InCluster bool    `json:"inCluster,omitempty"`
	Auth      AuthRef `json:"auth,omitzero"`
	CAFile    string  `json:"caFile,omitempty"`
	// ExtraWorkloadKinds are custom resources that can run images (ADR 0005).
	ExtraWorkloadKinds []WorkloadKind `json:"extraWorkloadKinds,omitempty"`
	// LastSnapshot keeps the last complete collection and reuses it, within
	// maxAge, when the cluster cannot be read (ADR 0003, opt-in).
	LastSnapshot *LastSnapshot `json:"lastSnapshot,omitempty"`
	// HelmReleases is read only by `collect --source helm` (ADR 0007).
	HelmReleases *HelmReleases `json:"helmReleases,omitempty"`
}

// WorkloadKind describes a custom resource and where its images are.
// Paths are dot-separated field names; "name[*]" walks every element of an
// array (e.g. "spec.workflowSpec.templates[*].container.image").
type WorkloadKind struct {
	Group    string `json:"group"`
	Version  string `json:"version"`
	Resource string `json:"resource"`
	Kind     string `json:"kind"`
	// PodSpecPaths point to pod specs (every container kind is read).
	PodSpecPaths []string `json:"podSpecPaths,omitempty"`
	// ImagePaths point to image reference strings.
	ImagePaths []string `json:"imagePaths,omitempty"`
	// AllowEmpty accepts objects without any image; otherwise such an
	// object makes the collection incomplete (a wrong path must not hide usage).
	AllowEmpty bool `json:"allowEmpty,omitempty"`
}

// LastSnapshot is where the last complete snapshot of a cluster is kept.
type LastSnapshot struct {
	File   string `json:"file,omitempty"`
	OCI    string `json:"oci,omitempty"`
	MaxAge string `json:"maxAge,omitempty"`
}

// HelmReleases selects the Helm release history read by `collect --source helm`.
type HelmReleases struct {
	Namespaces []string `json:"namespaces"`
	// Revisions limits the stored revisions read per release (0: all).
	Revisions int `json:"revisions,omitempty"`
	// Driver is Helm's storage driver: "secret" (default) or "configmap".
	Driver string `json:"driver,omitempty"`
	// AcknowledgeSecretAccess is required with the secret driver: reading
	// release Secrets needs get/list on every Secret of those namespaces.
	AcknowledgeSecretAccess *Acknowledgement `json:"acknowledgeSecretAccess,omitempty"`
}

// UsageSourceRef selects where a registry's usage comes from. Exactly one field is set.
type UsageSourceRef struct {
	Kubernetes *KubernetesSource `json:"kubernetes,omitempty"`
	Snapshot   *SnapshotSource   `json:"snapshot,omitempty"`
	External   string            `json:"external,omitempty"`
}

// KubernetesSource reads usage from allowlisted clusters.
type KubernetesSource struct {
	Clusters []string `json:"clusters"`
}

// SnapshotSource imports a usage snapshot produced elsewhere.
type SnapshotSource struct {
	File   string `json:"file,omitempty"`
	HTTPS  string `json:"https,omitempty"`
	OCI    string `json:"oci,omitempty"`
	MaxAge string `json:"maxAge,omitempty"`
}

// ExternalSource is a named, reusable snapshot source (spec 5.3).
type ExternalSource struct {
	Name string `json:"name"`
	SnapshotSource
}
