package providers

import (
	"context"
	"crypto/tls"
	"fmt"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// Endpoint is where a registry is reached, for network checks.
type Endpoint struct {
	Host      string // host[:port]
	PlainHTTP bool
	TLS       *tls.Config // nil: system roots
}

// Permission is the outcome of a side-effect-free delete permission check
// (ADR 0013).
type Permission string

// Permission outcomes.
const (
	PermissionGranted      Permission = "granted"
	PermissionDenied       Permission = "denied"
	PermissionUnverifiable Permission = "unverifiable"
)

// Prober is implemented by adapters that support preflight (phase 6). Every
// method is read-only on the registry.
type Prober interface {
	// Endpoint returns the address and TLS settings used by the adapter.
	Endpoint() Endpoint
	// Ping checks credentials against the registry API and returns the
	// server's Date header (zero if absent) for the clock skew check.
	Ping(ctx context.Context) (time.Time, error)
	// RepositoryExists reports whether repo exists (and can be read).
	RepositoryExists(ctx context.Context, repo string) (bool, error)
	// DeletePermission checks, without side effects, whether the
	// credentials may delete in repo; detail explains how it was decided.
	DeletePermission(ctx context.Context, repo string) (p Permission, detail string, err error)
}

// TagResolver resolves a tag to the manifest digest it points to now
// (HEAD, read-only). The usage collector uses it for references by tag
// (ADR 0024).
type TagResolver interface {
	ResolveTag(ctx context.Context, repo, tag string) (core.Digest, error)
	// ManifestExists reports whether digest is still in repo (apply checks
	// that a referrer's subject is gone before deleting it, ADR 0048).
	ManifestExists(ctx context.Context, repo string, digest core.Digest) (bool, error)
}

// ArtifactStore stores small artifacts (usage snapshots) in a repository of
// the registry: one blob with a media type, tagged. Pushing needs push
// permission on that repository only.
type ArtifactStore interface {
	PushArtifact(ctx context.Context, repo, tag, mediaType string, data []byte) (core.Digest, error)
	// FetchArtifact returns the blob of repo:tag; it fails when the artifact
	// type differs or the blob is larger than maxBytes.
	FetchArtifact(ctx context.Context, repo, tag, mediaType string, maxBytes int64) ([]byte, core.Digest, error)
}

// RepositoryChecker is the part of Prober AbsentOrMissingRepository needs.
type RepositoryChecker interface {
	RepositoryExists(ctx context.Context, repo string) (bool, error)
}

// AbsentOrMissingRepository resolves an ambiguous 404 on a delete: an
// absent manifest or tag is a no-op, but an absent repository is a
// configuration error (ErrRepositoryNotFound), never a deletion.
func AbsentOrMissingRepository(ctx context.Context, rc RepositoryChecker, repo string) (Outcome, error) {
	ok, err := rc.RepositoryExists(ctx, repo)
	switch {
	case err != nil:
		return "", err
	case !ok:
		return "", fmt.Errorf("%s: %w", repo, ErrRepositoryNotFound)
	}
	return NoOp, nil
}
