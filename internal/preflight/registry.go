package preflight

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/validate"
)

// checkRegistry runs the registry checks in order; a failed network or
// authentication step stops the rest, which could only fail too.
func checkRegistry(ctx context.Context, o Options, i int, failedClusters map[string]bool) RegistryResult {
	r := &o.File.Registries[i]
	c := &checks{name: r.Name, path: fmt.Sprintf("registries[%d]", i)}
	res := RegistryResult{Name: r.Name, Path: c.path}
	prober, p, ok := openProber(o, r, c)
	if ok && checkNetwork(ctx, o, prober.Endpoint(), c) && checkAPI(ctx, o, prober, c) {
		res.Reachable = true
		repos := checkRepositories(ctx, r, p, prober, c)
		checkDeletePermission(ctx, o, r, prober, repos, c)
	}
	clusterEffects(o, r, failedClusters, c)
	checkSnapshotSources(o, r, c)
	res.Checks = c.list
	return res
}

func openProber(o Options, r *config.Registry, c *checks) (providers.Prober, providers.Provider, bool) {
	p, err := o.Open(r)
	if err != nil {
		c.add(validate.StatusFail, "adapter", "%v", err)
		return nil, nil, false
	}
	prober, ok := p.(providers.Prober)
	if !ok {
		c.add(validate.StatusFail, "adapter", "this adapter does not support preflight; apply is blocked")
		return nil, nil, false
	}
	return prober, p, true
}

// checkNetwork: DNS, TCP and (unless plain HTTP) a verified TLS handshake.
func checkNetwork(ctx context.Context, o Options, ep providers.Endpoint, c *checks) bool {
	host, port := splitHostPort(ep)
	step, cancel := context.WithTimeout(ctx, o.StepTimeout)
	defer cancel()
	addrs, err := o.Net.LookupHost(step, host)
	if err != nil || len(addrs) == 0 {
		c.add(validate.StatusFail, "dns", "cannot resolve %s: %v", host, err)
		return false
	}
	c.add(validate.StatusOK, "dns", "%s resolves", host)
	conn, err := o.Net.DialContext(step, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		c.add(validate.StatusFail, "tcp", "cannot connect to %s:%s: %v", host, port, err)
		return false
	}
	defer func() { _ = conn.Close() }()
	c.add(validate.StatusOK, "tcp", "%s:%s accepts connections", host, port)
	if ep.PlainHTTP {
		c.add(validate.StatusWarn, "tls", "plain HTTP: no TLS (acknowledged in transport.plainHTTP)")
		return true
	}
	return checkTLS(step, conn, host, ep.TLS, c)
}

func checkTLS(ctx context.Context, conn net.Conn, host string, base *tls.Config, c *checks) bool {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if base != nil {
		cfg = base.Clone()
	}
	cfg.ServerName = host
	tc := tls.Client(conn, cfg)
	if err := tc.HandshakeContext(ctx); err != nil {
		c.add(validate.StatusFail, "tls", "TLS handshake with %s failed: %v", host, err)
		return false
	}
	st := tc.ConnectionState()
	expiry := st.PeerCertificates[0].NotAfter.UTC().Format(time.DateOnly)
	c.add(validate.StatusOK, "tls", "%s, certificate verified (expires %s)", tls.VersionName(st.Version), expiry)
	return true
}

func splitHostPort(ep providers.Endpoint) (string, string) {
	if h, p, err := net.SplitHostPort(ep.Host); err == nil {
		return strings.Trim(h, "[]"), p
	}
	if ep.PlainHTTP {
		return ep.Host, "80"
	}
	return ep.Host, "443"
}

// checkAPI: credentials accepted by the registry API, and clock skew.
func checkAPI(ctx context.Context, o Options, p providers.Prober, c *checks) bool {
	date, err := p.Ping(ctx)
	switch {
	case errors.Is(err, providers.ErrDenied):
		c.add(validate.StatusFail, "credentials", "credentials rejected: %v", err)
		return false
	case err != nil:
		c.add(validate.StatusFail, "api", "registry API check (GET /v2/) failed: %v", err)
		return false
	}
	c.add(validate.StatusOK, "credentials", "credentials accepted by the registry API")
	checkClock(o.Now, date, c)
	return true
}

// checkClock compares the registry's Date header with the reference time.
func checkClock(now, server time.Time, c *checks) {
	if server.IsZero() {
		c.add(validate.StatusWarn, "clock", "the %s sent no Date header; clock skew not checked", c.server())
		return
	}
	skew, direction := now.Sub(server), "ahead of"
	if skew < 0 {
		skew, direction = -skew, "behind"
	}
	if skew > MaxClockSkew {
		// The measured skew is not in the message: it changes every second
		// and would make two plans of the same state differ (plan hash).
		c.add(validate.StatusFail, "clock", "the reference time is %s the %s clock by more than %s (compare `date -u` with its Date header): age rules would be wrong", direction, c.server(), MaxClockSkew)
		return
	}
	c.add(validate.StatusOK, "clock", "clock skew within %s", MaxClockSkew)
}
