// Package spec describes each provider without depending on its SDK: naming
// rules for endpoints and repositories, allowed authentication types and data
// capabilities. Validation (phases 3 and 4) uses it; facts come from
// docs/providers/*.md and docs/auth/README.md.
package spec

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// AuthStatus classifies an authType for a provider.
type AuthStatus string

// Authentication statuses.
const (
	AuthPreferred   AuthStatus = "preferred"
	AuthSupported   AuthStatus = "supported"
	AuthDiscouraged AuthStatus = "discouraged" // blocked unless explicitly acknowledged
)

// Capabilities are the data and operations a provider exposes.
type Capabilities struct {
	LastPulled bool // last pull time per manifest (notPulledSinceDays)
	Untag      bool // remove a tag without deleting the manifest
	SelfHosted bool // operator-run registry: transport settings (CA, plain HTTP) allowed
	// NeedsDiscovery: no catalog without knowing the owners or projects in
	// advance, so discovery.repositories is required.
	NeedsDiscovery bool
}

// Provider is the static description of one provider.
type Provider struct {
	Name         string
	Aliases      []string // other values accepted in `provider:` (e.g. ovh for harbor)
	AuthTypes    map[string]AuthStatus
	Capabilities Capabilities
	endpoint     *regexp.Regexp
	endpointHelp string
	minRepoParts int
}

// repoPart is one path component of an OCI repository name (distribution-spec).
const repoPart = `[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*`

var repoRe = regexp.MustCompile(`^` + repoPart + `(?:/` + repoPart + `)*$`)

// hostRe accepts a DNS name or IP with an optional port.
const hostRe = `(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*(?::[0-9]{1,5})?`

var providers = map[string]*Provider{
	"acr": {
		Name: "acr", Capabilities: Capabilities{Untag: true},
		AuthTypes: map[string]AuthStatus{
			"workload-identity": AuthPreferred, "managed-identity": AuthSupported, "client-secret": AuthSupported,
			"client-cert": AuthSupported, "static-token": AuthSupported, "basic": AuthDiscouraged,
		},
		endpoint:     regexp.MustCompile(`^[a-z0-9]{5,50}\.azurecr\.(?:io|cn|us)$`),
		endpointHelp: "<name>.azurecr.io (5-50 lowercase alphanumerics)", minRepoParts: 1,
	},
	"ecr": {
		Name: "ecr", Capabilities: Capabilities{LastPulled: true, Untag: true},
		AuthTypes:    map[string]AuthStatus{"workload-identity": AuthPreferred, "oidc": AuthSupported, "static-token": AuthDiscouraged},
		endpoint:     regexp.MustCompile(`^[0-9]{12}\.dkr\.ecr\.[a-z0-9-]+\.amazonaws\.com(?:\.cn)?$`),
		endpointHelp: "<account>.dkr.ecr.<region>.amazonaws.com", minRepoParts: 1,
	},
	"gar": {
		Name: "gar", Capabilities: Capabilities{Untag: true, NeedsDiscovery: true},
		AuthTypes: map[string]AuthStatus{
			"workload-identity": AuthPreferred, "oidc": AuthSupported, "managed-identity": AuthSupported,
			"static-token": AuthSupported, "key-file": AuthDiscouraged,
		},
		endpoint:     regexp.MustCompile(`^(?:[a-z0-9-]+-docker\.pkg\.dev|(?:us\.|eu\.|asia\.)?gcr\.io)$`),
		endpointHelp: "<location>-docker.pkg.dev or [us.|eu.|asia.]gcr.io", minRepoParts: 2,
	},
	"ghcr": {
		Name: "ghcr", Capabilities: Capabilities{NeedsDiscovery: true},
		AuthTypes: map[string]AuthStatus{"static-token": AuthPreferred},
		endpoint:  regexp.MustCompile(`^ghcr\.io$`), endpointHelp: "ghcr.io", minRepoParts: 2,
	},
	"dockerhub": {
		Name: "dockerhub", Capabilities: Capabilities{LastPulled: true, NeedsDiscovery: true},
		AuthTypes:    map[string]AuthStatus{"static-token": AuthPreferred, "basic": AuthDiscouraged},
		endpoint:     regexp.MustCompile(`^(?:docker\.io|registry-1\.docker\.io|index\.docker\.io)$`),
		endpointHelp: "docker.io", minRepoParts: 2,
	},
	"digitalocean": {
		Name: "digitalocean", Aliases: []string{"do"}, Capabilities: Capabilities{Untag: true},
		AuthTypes: map[string]AuthStatus{"static-token": AuthPreferred, "docker-config": AuthSupported},
		endpoint:  regexp.MustCompile(`^registry\.digitalocean\.com$`), endpointHelp: "registry.digitalocean.com", minRepoParts: 2,
	},
	"harbor": {
		Name: "harbor", Aliases: []string{"ovh"}, Capabilities: Capabilities{LastPulled: true, Untag: true, SelfHosted: true},
		AuthTypes: map[string]AuthStatus{"robot-account": AuthPreferred, "oidc-cli-secret": AuthSupported, "basic": AuthDiscouraged},
		endpoint:  regexp.MustCompile(`^` + hostRe + `$`), endpointHelp: "host[:port]", minRepoParts: 2,
	},
	"oci": {
		Name: "oci", Capabilities: Capabilities{Untag: true, SelfHosted: true},
		AuthTypes: map[string]AuthStatus{
			"basic": AuthSupported, "static-token": AuthSupported, "docker-config": AuthSupported, "client-cert": AuthSupported,
			"anonymous": AuthDiscouraged, // local tests and public read-only mirrors
		},
		endpoint: regexp.MustCompile(`^` + hostRe + `$`), endpointHelp: "host[:port]", minRepoParts: 1,
	},
}

// Lookup finds a provider by name or alias.
func Lookup(name string) (*Provider, bool) {
	for _, p := range providers {
		if p.Name == name || slices.Contains(p.Aliases, name) {
			return p, true
		}
	}
	return nil, false
}

// Names lists every provider name, sorted.
func Names() []string {
	out := make([]string, 0, len(providers))
	for n := range providers {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// ValidateEndpoint checks the registry endpoint (host, no scheme or path).
func (p *Provider) ValidateEndpoint(endpoint string) error {
	if strings.Contains(endpoint, "://") || strings.Contains(endpoint, "/") {
		return fmt.Errorf("endpoint must be a host name without scheme or path, got %q", endpoint)
	}
	if !p.endpoint.MatchString(strings.ToLower(endpoint)) {
		return fmt.Errorf("endpoint %q does not match %s for provider %s", endpoint, p.endpointHelp, p.Name)
	}
	return nil
}

// ValidateRepository checks a repository name (no glob characters).
func (p *Provider) ValidateRepository(name string) error {
	if !repoRe.MatchString(name) {
		return fmt.Errorf("repository %q is not a valid OCI repository name", name)
	}
	if n := strings.Count(name, "/") + 1; n < p.minRepoParts {
		return fmt.Errorf("repository %q needs at least %d path components for provider %s", name, p.minRepoParts, p.Name)
	}
	return nil
}

// AuthTypeNames lists the provider's authTypes, sorted.
func (p *Provider) AuthTypeNames() []string {
	out := make([]string, 0, len(p.AuthTypes))
	for n := range p.AuthTypes {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
