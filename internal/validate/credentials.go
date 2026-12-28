package validate

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
)

// authRequirement lists the parameters and secret references an authType needs.
// eitherUsername allows the user name as a parameter or a secret reference.
type authRequirement struct {
	params, secrets []string
	eitherUsername  bool
}

var authRequirements = map[string]authRequirement{
	"basic":           {secrets: []string{"password"}, eitherUsername: true},
	"static-token":    {secrets: []string{"token"}},
	"docker-config":   {secrets: []string{"config"}},
	"client-cert":     {secrets: []string{"cert", "key"}},
	"key-file":        {secrets: []string{"keyFile"}},
	"client-secret":   {params: []string{"clientId", "tenantId"}, secrets: []string{"clientSecret"}},
	"robot-account":   {secrets: []string{"password"}, eitherUsername: true},
	"oidc-cli-secret": {secrets: []string{"password"}, eitherUsername: true},
	// workload-identity, managed-identity and oidc get their credentials from the platform.
}

// providerAuthRequirements override authRequirements for one provider
// ("provider/authType"): the same authType name can need different inputs.
var providerAuthRequirements = map[string]authRequirement{
	// ACR scope-map token: token name (user name) plus token password.
	"acr/static-token": {secrets: []string{"token"}, eitherUsername: true},
	// ECR access keys: an access key ID and its secret (discouraged).
	"ecr/static-token": {secrets: []string{"accessKeyId", "secretAccessKey"}},
	// ACR client-cert is a service principal certificate, not mTLS.
	"acr/client-cert": {params: []string{"clientId", "tenantId"}, secrets: []string{"cert", "key"}},
}

// requirementsFor returns the inputs authType needs for provider.
func requirementsFor(provider, authType string) authRequirement {
	if r, ok := providerAuthRequirements[provider+"/"+authType]; ok {
		return r
	}
	return authRequirements[authType]
}

// AuthNeed is what an authType needs from the configuration: parameters,
// secret references and, when Username is set, a user name as either a
// parameter or a secret reference. The init wizard asks exactly this.
type AuthNeed struct {
	Params, Secrets []string
	Username        bool
}

// AuthNeeds returns the inputs authType needs for provider.
func AuthNeeds(provider, authType string) AuthNeed {
	r := requirementsFor(provider, authType)
	return AuthNeed{Params: r.params, Secrets: r.secrets, Username: r.eitherUsername}
}

// clusterAuthTypes are the authentication types of remote clusters (ADR
// 0005); workload-identity uses the pod's cloud identity (ADR 0050).
var clusterAuthTypes = map[string]authRequirement{
	"token":             {secrets: []string{"token"}},
	"client-cert":       {secrets: []string{"cert", "key"}},
	"kubeconfig":        {secrets: []string{"kubeconfig"}},
	"workload-identity": {params: []string{"cloud"}},
}

// clusterClouds are the clouds of a workload-identity cluster and the
// params each one needs besides cloud.
var clusterClouds = map[string][]string{
	"aws":   {"clusterName", "region"},
	"azure": nil,
	"gcp":   nil,
}

var (
	sensitiveParam = regexp.MustCompile(`(?i)(password|secret|token|credential|private|apikey|api_key)`)
	secretValue    = regexp.MustCompile(`^(?:ghp_|gho_|github_pat_|dop_v1_|doo_v1_|dckr_pat_|dckr_oat_|AKIA|ASIA|xox[bp]-)|^eyJ[\w-]{8,}\.[\w-]{8,}\.|-----BEGIN `)
)

// phaseCredentials checks authentication offline (spec 5.9 phase 4).
func phaseCredentials(st *state, c *collector) {
	p, _ := spec.Lookup(st.file.Provider)
	for i, r := range st.file.Registries {
		if st.opts.Registry != "" && r.Name != st.opts.Registry {
			continue
		}
		at := fmt.Sprintf("registries[%d].authRef", i)
		if checkAuthType(r.AuthRef, p, at, c) {
			checkAuthRefs(st, r.AuthRef, requirementsFor(p.Name, r.AuthRef.AuthType), at, c)
		}
		checkTransportFiles(st, &st.file.Registries[i], fmt.Sprintf("registries[%d]", i), c)
	}
	for i, cl := range st.clusters {
		if cl.Auth.AuthType == "" {
			continue
		}
		at := fmt.Sprintf("%s[%d].auth", st.clustersAt, i)
		req, ok := clusterAuthTypes[cl.Auth.AuthType]
		if !ok {
			c.fail("auth-type", at+".authType", fmt.Sprintf("cluster authType %q is not supported (allowed: %s)", cl.Auth.AuthType, keys(clusterAuthTypes)))
			continue
		}
		checkAuthRefs(st, cl.Auth, req, at, c)
		if cl.Auth.AuthType == "workload-identity" {
			checkCloud(cl.Auth, at, c)
		}
	}
}

// checkCloud: a known cloud and the params it needs (ADR 0050).
func checkCloud(a config.AuthRef, at string, c *collector) {
	cloud := a.Params["cloud"]
	need, ok := clusterClouds[cloud]
	if !ok {
		if cloud != "" {
			c.fail("auth-ref", at+".params.cloud", fmt.Sprintf("workload-identity cloud %q is not supported (allowed: %s)", cloud, strings.Join(slices.Sorted(maps.Keys(clusterClouds)), ", ")))
		}
		return
	}
	for _, p := range need {
		if a.Params[p] == "" {
			c.fail("auth-ref", at+".params."+p, fmt.Sprintf("workload-identity on %s requires params.%s", cloud, p))
		}
	}
}

// checkAuthType: allowed for the provider; discouraged needs an exception.
func checkAuthType(a config.AuthRef, p *spec.Provider, at string, c *collector) bool {
	status, ok := p.AuthTypes[a.AuthType]
	switch {
	case !ok:
		c.fail("auth-type", at+".authType", fmt.Sprintf("authType %q is not supported by provider %s (allowed: %s)", a.AuthType, p.Name, strings.Join(p.AuthTypeNames(), ", ")))
		return false
	case status == spec.AuthDiscouraged && a.AllowDiscouragedAuth == nil:
		c.fail("auth-type", at+".authType", fmt.Sprintf("authType %q is discouraged for %s; use a preferred type or set allowDiscouragedAuth with a reason", a.AuthType, p.Name))
		return false
	case status == spec.AuthDiscouraged:
		c.warn("auth-type", at+".authType", fmt.Sprintf("discouraged authType %q allowed by exception: %s", a.AuthType, a.AllowDiscouragedAuth.Reason))
	default:
		c.ok("auth-type", at+".authType", fmt.Sprintf("authType %s (%s)", a.AuthType, status))
	}
	return true
}

// checkAuthRefs checks required references, plain-text secrets and that every
// referenced variable or file exists.
func checkAuthRefs(st *state, a config.AuthRef, req authRequirement, at string, c *collector) {
	checkRequired(a, req, at, c)
	checkPlainSecrets(a, at, c)
	for _, role := range sortedRoles(a.SecretRefs) {
		checkSecretRef(st, a.SecretRefs[role], fmt.Sprintf("%s.secretRefs.%s", at, role), c)
	}
}

func checkRequired(a config.AuthRef, req authRequirement, at string, c *collector) {
	for _, p := range req.params {
		if a.Params[p] == "" {
			c.fail("auth-ref", at+".params."+p, fmt.Sprintf("authType %s requires params.%s", a.AuthType, p))
		}
	}
	for _, s := range req.secrets {
		if _, ok := a.SecretRefs[s]; !ok {
			c.fail("auth-ref", at+".secretRefs."+s, fmt.Sprintf("authType %s requires secretRefs.%s", a.AuthType, s))
		}
	}
	if req.eitherUsername && a.Params["username"] == "" && a.SecretRefs["username"] == (config.SecretRef{}) {
		c.fail("auth-ref", at+".params.username", fmt.Sprintf("authType %s requires a username (params.username or secretRefs.username)", a.AuthType))
	}
}

// checkPlainSecrets rejects secrets written into params (constraint 6).
func checkPlainSecrets(a config.AuthRef, at string, c *collector) {
	for k, v := range a.Params {
		if sensitiveParam.MatchString(k) || secretValue.MatchString(v) {
			c.fail("plain-secret", at+".params."+k, "looks like a secret in plain text; reference it with secretRefs (env or file) instead")
		}
	}
}

// checkSecretRef: the environment variable is set and non-empty, or the file
// exists, is a regular file and is not readable by other users.
func checkSecretRef(st *state, ref config.SecretRef, at string, c *collector) {
	if ref.Env != "" {
		if v, ok := st.opts.LookupEnv(ref.Env); !ok || v == "" {
			c.fail("secret-ref", at+".env", fmt.Sprintf("environment variable %s is not set or empty", ref.Env))
			return
		}
		c.ok("secret-ref", at+".env", "environment variable "+ref.Env+" is set")
		return
	}
	checkSecretFile(st, resolvePath(st.baseDir, ref.File), at+".file", c)
}

func checkSecretFile(st *state, file, at string, c *collector) {
	fi, err := st.opts.Stat(file)
	switch {
	case err != nil:
		c.fail("secret-ref", at, fmt.Sprintf("secret file %s is not accessible: %v", file, err))
	case !fi.Mode().IsRegular():
		c.fail("secret-ref", at, fmt.Sprintf("secret file %s is not a regular file", file))
	case fi.Mode().Perm()&0o077 != 0 && st.file.StrictSecretFilePermissions:
		c.fail("secret-permissions", at, fmt.Sprintf("secret file %s has mode %v; group/other must have no access (strictSecretFilePermissions)", file, fi.Mode().Perm()))
	case fi.Mode().Perm()&0o077 != 0:
		c.warn("secret-permissions", at, fmt.Sprintf("secret file %s has mode %v; prefer 0400 or 0600 (ADR 0030)", file, fi.Mode().Perm()))
	default:
		c.ok("secret-ref", at, "secret file accessible")
	}
}

func sortedRoles(m map[string]config.SecretRef) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func keys[V any](m map[string]V) string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}
