// Package snapshots moves usage snapshots between the clusters that collect
// them and the run that consumes them (push topology, ADR 0003): as OCI
// artifacts in a registry repository, or over HTTPS. Snapshots are small
// JSON documents; every read is size-bounded and digest-verified (OCI) and
// freshness is checked by the caller (maxAge).
package snapshots

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// MediaType is the artifact type and layer media type of a usage snapshot.
const MediaType = core.UsageSnapshotArtifactType

// MaxBytes bounds a snapshot document.
const MaxBytes = 64 << 20

// Ref is an OCI snapshot location: registry host, repository and tag.
type Ref struct {
	Host, Repository, Tag string
}

func (r Ref) String() string { return r.Host + "/" + r.Repository + ":" + r.Tag }

// ParseRef parses "host[:port]/repository:tag". The host is explicit: Docker
// Hub short names are not accepted for snapshots.
func ParseRef(s string) (Ref, error) {
	ref, err := usage.ParseReference(s)
	switch {
	case err != nil:
		return Ref{}, err
	case ref.Digest != "":
		return Ref{}, fmt.Errorf("%q: use a tag, not a digest (the collector moves the tag on every run)", s)
	case ref.Tag == "":
		return Ref{}, fmt.Errorf("%q: a tag is required", s)
	case len(s) < len(ref.Registry) || s[:len(ref.Registry)] != ref.Registry:
		return Ref{}, fmt.Errorf("%q: the registry host must be explicit", s)
	}
	return Ref{Host: ref.Registry, Repository: ref.Repository, Tag: ref.Tag}, nil
}

// Encode serialises a snapshot (sorted by the collector, so deterministic).
func Encode(s usage.Snapshot) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Publish pushes a snapshot as an OCI artifact.
func Publish(ctx context.Context, store providers.ArtifactStore, ref Ref, s usage.Snapshot) (core.Digest, error) {
	data, err := Encode(s)
	if err != nil {
		return "", err
	}
	return store.PushArtifact(ctx, ref.Repository, ref.Tag, MediaType, data)
}

// FetchOCI reads a snapshot artifact.
func FetchOCI(ctx context.Context, store providers.ArtifactStore, ref Ref) (usage.Snapshot, error) {
	data, _, err := store.FetchArtifact(ctx, ref.Repository, ref.Tag, MediaType, MaxBytes)
	if err != nil {
		return usage.Snapshot{}, err
	}
	return usage.Decode(bytes.NewReader(data))
}

// errRedirect refuses redirects: a snapshot URL is fetched from exactly the
// declared host.
var errRedirect = errors.New("redirects are not followed for snapshot URLs")

// HTTPClient is the client for HTTPS snapshot sources: TLS 1.2+, 30 s
// timeout, no redirects.
func HTTPClient() *http.Client {
	return &http.Client{
		Timeout:       30 * time.Second,
		Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirect },
	}
}

// FetchHTTPS reads a snapshot from an https URL.
func FetchHTTPS(ctx context.Context, client *http.Client, url string) (usage.Snapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return usage.Snapshot{}, err
	}
	if req.URL.Scheme != "https" {
		return usage.Snapshot{}, fmt.Errorf("%s: only https is allowed", url)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return usage.Snapshot{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return usage.Snapshot{}, fmt.Errorf("GET %s: HTTP %d", url, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return usage.Snapshot{}, err
	}
	if len(data) > MaxBytes {
		return usage.Snapshot{}, fmt.Errorf("GET %s: snapshot larger than %d bytes", url, MaxBytes)
	}
	return usage.Decode(bytes.NewReader(data))
}
