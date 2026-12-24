package oci

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	godigest "github.com/opencontainers/go-digest"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry"
	orasauth "oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/errcode"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

var _ providers.Prober = (*Adapter)(nil)

// probeDigest cannot exist: it is only used to obtain a token for a scope.
const probeDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

// Endpoint implements providers.Prober.
func (a *Adapter) Endpoint() providers.Endpoint {
	return providers.Endpoint{Host: a.endpoint, PlainHTTP: a.plainHTTP, TLS: a.tls}
}

// Ping sends an authenticated GET /v2/ (the API version check of the
// Distribution spec) and returns the Date header.
func (a *Adapter) Ping(ctx context.Context) (time.Time, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.BaseURL()+"/v2/", nil)
	if err != nil {
		return time.Time{}, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return time.Time{}, classify(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, classify(errorResponse(resp))
	}
	date, _ := http.ParseTime(resp.Header.Get("Date"))
	return date, nil
}

// RepositoryExists asks for one tag (GET /v2/<name>/tags/list?n=1).
func (a *Adapter) RepositoryExists(ctx context.Context, repo string) (bool, error) {
	ref := registry.Reference{Registry: a.endpoint, Repository: repo}
	if err := ref.ValidateRepository(); err != nil {
		return false, err
	}
	ctx = orasauth.AppendRepositoryScope(ctx, ref, orasauth.ActionPull)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.BaseURL()+"/v2/"+repo+"/tags/list?n=1", nil)
	if err != nil {
		return false, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return false, classify(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusOK {
		return true, nil
	}
	er := errorResponse(resp)
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	return false, classify(er)
}

// DeletePermission requests a token for repository:<repo>:pull,delete through
// a read-only request (HEAD of a digest that cannot exist) and reads the
// granted actions from the token's "access" claim. Token servers return the
// intersection of requested and granted actions (distribution token spec),
// so a JWT without "delete" means denied. Opaque tokens and Basic auth cannot
// be inspected (docs/providers/oci.md §7).
func (a *Adapter) DeletePermission(ctx context.Context, repo string) (providers.Permission, string, error) {
	ref := registry.Reference{Registry: a.endpoint, Repository: repo, Reference: probeDigest}
	if err := ref.Validate(); err != nil {
		return "", "", err
	}
	rec := &recordingCache{Cache: orasauth.NewCache()}
	probe := *a.client
	probe.Cache = rec
	ctx = orasauth.AppendRepositoryScope(ctx, ref, orasauth.ActionPull, orasauth.ActionDelete)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, a.manifestURL(ref), nil)
	if err != nil {
		return "", "", err
	}
	resp, err := probe.Do(req)
	if err != nil {
		return "", "", classify(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", "", classify(&errcode.ErrorResponse{Method: req.Method, URL: req.URL, StatusCode: resp.StatusCode})
	}
	return permissionFromToken(rec.bearer(), repo)
}

// permissionFromToken decides from the token's access claim.
func permissionFromToken(token, repo string) (providers.Permission, string, error) {
	if token == "" {
		return providers.PermissionUnverifiable, "no bearer token flow (anonymous, Basic auth or mTLS): the registry offers no permission introspection", nil
	}
	actions, ok := accessActions(token, repo)
	switch {
	case !ok:
		return providers.PermissionUnverifiable, "the registry token is not a JWT with an access claim; permissions cannot be read", nil
	case slices.Contains(actions, orasauth.ActionDelete) || slices.Contains(actions, "*"):
		return providers.PermissionGranted, "token grants delete on " + repo, nil
	default:
		return providers.PermissionDenied, fmt.Sprintf("token grants %v on %s, not delete", actions, repo), nil
	}
}

// accessActions decodes the JWT payload (unverified: it only informs the
// check) and returns the actions granted on repository repo.
func accessActions(token, repo string) ([]string, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil, false
	}
	var claims struct {
		Access *[]struct {
			Type    string   `json:"type"`
			Name    string   `json:"name"`
			Actions []string `json:"actions"`
		} `json:"access"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Access == nil {
		return nil, false
	}
	var out []string
	for _, a := range *claims.Access {
		if strings.EqualFold(a.Type, "repository") && a.Name == repo {
			out = append(out, a.Actions...)
		}
	}
	return out, true
}

// recordingCache wraps an oras-go cache and remembers the last bearer token
// stored, so the probe can inspect the token oras-go obtained.
type recordingCache struct {
	orasauth.Cache
	mu   sync.Mutex
	last string
}

// Set implements orasauth.Cache.
func (c *recordingCache) Set(ctx context.Context, registry string, scheme orasauth.Scheme, key string, fetch func(context.Context) (string, error)) (string, error) {
	tok, err := c.Cache.Set(ctx, registry, scheme, key, fetch)
	if err == nil && scheme == orasauth.SchemeBearer {
		c.mu.Lock()
		c.last = tok
		c.mu.Unlock()
	}
	return tok, err
}

func (c *recordingCache) bearer() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

var _ providers.TagResolver = (*Adapter)(nil)

// Head returns the descriptor (digest, media type, size) of repo:ref, a
// tag or a digest, with a HEAD request: on registries that count manifest
// GETs as pulls (Docker Hub) it counts nothing. ok is false when the
// manifest does not exist.
func (a *Adapter) Head(ctx context.Context, repo, ref string) (ocispec.Descriptor, bool, error) {
	r, err := a.repository(repo)
	if err != nil {
		return ocispec.Descriptor{}, false, err
	}
	desc, err := r.Resolve(ctx, ref)
	if errors.Is(err, errdef.ErrNotFound) {
		return ocispec.Descriptor{}, false, nil
	}
	if err != nil {
		return ocispec.Descriptor{}, false, fmt.Errorf("resolve %s:%s: %w", repo, ref, classify(err))
	}
	return desc, true, nil
}

// ManifestExists reports whether repo@digest exists (HEAD by digest).
func (a *Adapter) ManifestExists(ctx context.Context, repo string, digest core.Digest) (bool, error) {
	if err := godigest.Digest(digest).Validate(); err != nil {
		return false, fmt.Errorf("check %s@%s: %w", repo, digest, err)
	}
	_, ok, err := a.Head(ctx, repo, string(digest))
	return ok, err
}

// ResolveTag returns the digest repo:tag points to (HEAD of the manifest),
// or providers.ErrNotFound when the tag does not exist.
func (a *Adapter) ResolveTag(ctx context.Context, repo, tag string) (core.Digest, error) {
	if !tagRe.MatchString(tag) {
		return "", fmt.Errorf("resolve %s:%s: invalid tag", repo, tag)
	}
	r, err := a.repository(repo)
	if err != nil {
		return "", err
	}
	desc, err := r.Resolve(ctx, tag)
	if isManifestUnknown(err) {
		return "", fmt.Errorf("resolve %s:%s: %w", repo, tag, providers.ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("resolve %s:%s: %w", repo, tag, classify(err))
	}
	return core.Digest(desc.Digest.String()), nil
}
