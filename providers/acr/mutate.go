package acr

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

// Delete removes a manifest by digest through the Distribution API
// (DELETE /v2/{name}/manifests/{digest}); ACR deletes its tags with it and
// reclaims unique layers asynchronously. A 404 is a no-op.
func (a *Adapter) Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error) {
	return a.reg.Delete(ctx, repo, digest)
}

// Untag removes one tag (DELETE /acr/v1/{name}/_tags/{reference}, 202 or
// 404). With the untagged-manifest retention policy enabled, the manifest is
// deleted later by ACR itself (docs/providers/acr.md §6).
func (a *Adapter) Untag(ctx context.Context, repo, tag string) (providers.Outcome, error) {
	if !oci.ValidTag(tag) {
		return "", fmt.Errorf("untag %s:%s: invalid tag", repo, tag)
	}
	u, err := url.Parse(a.reg.BaseURL() + "/acr/v1/" + repo + "/_tags/" + tag)
	if err != nil {
		return "", err
	}
	u.RawQuery = url.Values{"api-version": {apiVersion}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, u.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := a.reg.Do(req)
	if err != nil {
		return "", fmt.Errorf("untag %s:%s: %w", repo, tag, oci.Classify(err))
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusAccepted, http.StatusOK, http.StatusNoContent:
		return providers.Untagged, nil
	}
	err = oci.ErrorResponse(resp)
	if oci.IsNotFound(err) {
		return providers.NoOp, nil
	}
	return "", fmt.Errorf("untag %s:%s: %w", repo, tag, oci.Classify(err))
}
