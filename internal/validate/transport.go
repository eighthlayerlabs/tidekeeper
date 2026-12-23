package validate

import (
	"fmt"
	"net"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
)

// checkDiscovery: explicit repository lists hold exact, valid names.
func checkDiscovery(r *config.Registry, p *spec.Provider, base string, c *collector) {
	if p.Capabilities.NeedsDiscovery && (r.Discovery == nil || len(r.Discovery.Repositories) == 0) {
		c.fail("discovery", base+".discovery.repositories",
			fmt.Sprintf("provider %s has no repository catalog: list the repositories to manage in discovery.repositories", p.Name))
	}
	if r.Discovery == nil {
		return
	}
	for j, name := range r.Discovery.Repositories {
		if err := p.ValidateRepository(name); err != nil {
			c.fail("discovery", fmt.Sprintf("%s.discovery.repositories[%d]", base, j), err.Error()+" (exact names only, no patterns)")
		}
	}
}

// checkTransport: only self-hosted providers accept transport settings, and
// plain HTTP never carries credentials over a network.
func checkTransport(r *config.Registry, p *spec.Provider, base string, c *collector) {
	t := r.Transport
	if t == nil {
		return
	}
	at := base + ".transport"
	if !p.Capabilities.SelfHosted {
		c.fail("transport", at, fmt.Sprintf("provider %s does not accept transport settings (managed service endpoints use public TLS)", p.Name))
		return
	}
	if t.PlainHTTP == nil {
		return
	}
	switch {
	case t.CAFile != "":
		c.fail("transport", at+".plainHTTP", "plainHTTP and caFile are mutually exclusive")
	case r.AuthRef.AuthType != "anonymous" && !isLoopback(r.Endpoint):
		c.fail("transport", at+".plainHTTP", fmt.Sprintf("authType %s would send credentials in clear text to %s; plain HTTP is allowed only for anonymous access or loopback endpoints", r.AuthRef.AuthType, r.Endpoint))
	default:
		c.warn("transport", at+".plainHTTP", "plain HTTP (no TLS) allowed by acknowledgement: "+t.PlainHTTP.Reason)
	}
}

// isLoopback reports whether the endpoint host is localhost or a loopback IP.
func isLoopback(endpoint string) bool {
	host := endpoint
	if h, _, err := net.SplitHostPort(endpoint); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// checkTransportFiles: the CA bundle exists and is a regular file (phase 4).
func checkTransportFiles(st *state, r *config.Registry, base string, c *collector) {
	if r.Transport == nil || r.Transport.CAFile == "" {
		return
	}
	at := base + ".transport.caFile"
	file := resolvePath(st.baseDir, r.Transport.CAFile)
	fi, err := st.opts.Stat(file)
	switch {
	case err != nil:
		c.fail("ca-file", at, fmt.Sprintf("CA file %s is not accessible: %v", file, err))
	case !fi.Mode().IsRegular():
		c.fail("ca-file", at, fmt.Sprintf("CA file %s is not a regular file", file))
	default:
		c.ok("ca-file", at, "CA file accessible")
	}
}
