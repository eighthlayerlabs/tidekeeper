package oci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"

	godigest "github.com/opencontainers/go-digest"

	"oras.land/oras-go/v2/errdef"
	"oras.land/oras-go/v2/registry"
	orasauth "oras.land/oras-go/v2/registry/remote/auth"
	"oras.land/oras-go/v2/registry/remote/errcode"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// tagRe is the distribution-spec tag grammar; it also keeps the tag from
// altering the request path.
var tagRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)

// Delete removes a manifest by digest. The manifest is resolved first so the
// delete goes to the manifest endpoint with its media type (oras-go keeps the
// referrers tag-schema index consistent for manifests with a subject). An
// already absent manifest is a no-op; an absent repository is an error (a
// HEAD 404 has no body to tell them apart, so the repository is checked).
func (a *Adapter) Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error) {
	// Never a tag: Resolve accepts tags, and the delete would remove the
	// whole manifest behind it.
	if err := godigest.Digest(digest).Validate(); err != nil {
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, err)
	}
	r, err := a.repository(repo)
	if err != nil {
		return "", err
	}
	desc, err := r.Resolve(ctx, string(digest))
	if err == nil {
		err = r.Manifests().Delete(ctx, desc)
	}
	switch {
	case err == nil:
		return providers.Deleted, nil
	case isManifestUnknown(err):
		return providers.AbsentOrMissingRepository(ctx, a, repo)
	default:
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, classify(err))
	}
}

// Untag deletes the tag reference only (DELETE /v2/<name>/manifests/<tag>,
// OPTIONAL in the spec). On distribution this removes the tag and keeps the
// manifest; other registries may differ (docs/providers/oci.md §4).
func (a *Adapter) Untag(ctx context.Context, repo, tag string) (providers.Outcome, error) {
	if !tagRe.MatchString(tag) {
		return "", fmt.Errorf("untag %s:%s: invalid tag", repo, tag)
	}
	ref := registry.Reference{Registry: a.endpoint, Repository: repo, Reference: tag}
	if err := ref.Validate(); err != nil {
		return "", fmt.Errorf("untag %s:%s: %w", repo, tag, err)
	}
	ctx = orasauth.AppendRepositoryScope(ctx, ref, orasauth.ActionDelete)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, a.manifestURL(ref), nil)
	if err != nil {
		return "", err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("untag %s:%s: %w", repo, tag, classify(err))
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusAccepted, http.StatusOK, http.StatusNoContent:
		return providers.Untagged, nil
	}
	err = errorResponse(resp)
	if isManifestUnknown(err) {
		return providers.NoOp, nil
	}
	return "", fmt.Errorf("untag %s:%s: %w", repo, tag, classify(err))
}

func (a *Adapter) manifestURL(ref registry.Reference) string {
	scheme := "https"
	if a.plainHTTP {
		scheme = "http"
	}
	u := url.URL{Scheme: scheme, Host: ref.Host(), Path: "/v2/" + ref.Repository + "/manifests/" + ref.Reference}
	return u.String()
}

// ValidTag reports whether tag follows the distribution-spec tag grammar.
func ValidTag(tag string) bool { return tagRe.MatchString(tag) }

// ErrorResponse reads a non-success response into an error carrying the
// status and the registry's error codes (bounded read).
func ErrorResponse(resp *http.Response) error { return errorResponse(resp) }

// IsNotFound reports a 404 for the object itself: deleting it again is a
// no-op. A missing repository (NAME_UNKNOWN) is not.
func IsNotFound(err error) bool { return isManifestUnknown(err) }

// Classify wraps registry errors with the provider-independent sentinels.
func Classify(err error) error { return classify(err) }

// maxErrorBody bounds error responses read from the registry.
const maxErrorBody = 64 << 10

// errorResponse converts a non-success response into an errcode.ErrorResponse.
func errorResponse(resp *http.Response) error {
	er := &errcode.ErrorResponse{Method: resp.Request.Method, URL: resp.Request.URL, StatusCode: resp.StatusCode}
	var body struct {
		Errors errcode.Errors `json:"errors"`
	}
	if b, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody)); err == nil && json.Unmarshal(b, &body) == nil {
		er.Errors = body.Errors
	}
	return er
}

// isManifestUnknown reports a 404 for the manifest itself (already gone).
// NAME_UNKNOWN (missing repository) is not a no-op: it signals a wrong
// configuration and must surface.
func isManifestUnknown(err error) bool {
	var er *errcode.ErrorResponse
	if errors.As(err, &er) {
		return er.StatusCode == http.StatusNotFound && !hasCode(er, errcode.ErrorCodeNameUnknown)
	}
	return errors.Is(err, errdef.ErrNotFound)
}

func hasCode(er *errcode.ErrorResponse, code string) bool {
	for _, e := range er.Errors {
		if e.Code == code {
			return true
		}
	}
	return false
}

// classify wraps registry errors with the provider-independent sentinels.
func classify(err error) error {
	var er *errcode.ErrorResponse
	if !errors.As(err, &er) {
		return err
	}
	switch {
	case er.StatusCode == http.StatusUnauthorized || er.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %w", providers.ErrDenied, err)
	case er.StatusCode == http.StatusMethodNotAllowed || hasCode(er, errcode.ErrorCodeUnsupported):
		return fmt.Errorf("%w: %w", providers.ErrUnsupported, err)
	case er.StatusCode == http.StatusNotFound && hasCode(er, errcode.ErrorCodeNameUnknown):
		return fmt.Errorf("%w: %w", providers.ErrRepositoryNotFound, err)
	}
	return err
}

// classifyCatalog maps catalog failures: a missing route means no catalog.
func classifyCatalog(err error) error {
	var er *errcode.ErrorResponse
	if errors.As(err, &er) && (er.StatusCode == http.StatusNotFound || er.StatusCode == http.StatusMethodNotAllowed) {
		return fmt.Errorf("%w: %w", providers.ErrNoCatalog, err)
	}
	return classify(err)
}
