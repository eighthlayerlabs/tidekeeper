package providers

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// linkNextRe extracts the target of an RFC 8288 Link header with rel="next".
var linkNextRe = regexp.MustCompile(`<([^>]+)>\s*;\s*rel="?next"?`)

// NextPage resolves the rel="next" Link of a paginated response against the
// request URL. It returns nil when there is no next page. A next page on a
// different scheme or host is rejected: following it would send credentials
// to another server and allow probing internal networks (the class of
// GO-2026-6497 in oras-go).
func NextPage(current *url.URL, link string) (*url.URL, error) {
	m := linkNextRe.FindStringSubmatch(link)
	if m == nil {
		return nil, nil
	}
	ref, err := url.Parse(strings.TrimSpace(m[1]))
	if err != nil {
		return nil, fmt.Errorf("invalid Link header: %w", err)
	}
	next := current.ResolveReference(ref)
	if next.Scheme != current.Scheme || next.Host != current.Host {
		return nil, fmt.Errorf("pagination Link points to another origin (%s://%s)", next.Scheme, next.Host)
	}
	return next, nil
}

// SignatureTagArtifactType marks manifests reachable only through cosign's
// tag scheme ("sha256-<hex>.sig", ".att", ".sbom"). Those signatures and
// attestations use an image config, so without the marker they would be
// evaluated as images; with it they stay out of scope by default (ADR 0003).
const SignatureTagArtifactType = "application/vnd.tidekeeper.cosign-tag-scheme"

var signatureTagRe = regexp.MustCompile(`^sha256-[0-9a-f]{64}\.(?:sig|att|sbom)$`)

// MarkSignatureTags sets SignatureTagArtifactType on manifests whose every tag
// follows cosign's tag scheme and that carry no artifact type yet.
func MarkSignatureTags(ms []core.Manifest) {
	for i := range ms {
		m := &ms[i]
		if m.ArtifactType != "" || len(m.Tags) == 0 {
			continue
		}
		all := true
		for _, t := range m.Tags {
			all = all && signatureTagRe.MatchString(t.Name)
		}
		if all {
			m.ArtifactType = SignatureTagArtifactType
		}
	}
}
