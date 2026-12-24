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
// different scheme or host is rejected (SameOrigin).
func NextPage(current *url.URL, link string) (*url.URL, error) {
	m := linkNextRe.FindStringSubmatch(link)
	if m == nil {
		return nil, nil
	}
	return SameOrigin(current, strings.TrimSpace(m[1]))
}

// SameOrigin resolves a provider's "next page" reference against the
// request URL and returns nil when next is empty. A next page on a
// different scheme or host is an error: following it would send the
// credentials to another server and allow probing internal networks (the
// class of GO-2026-6497 in oras-go). Every paginated listing goes through
// it.
func SameOrigin(current *url.URL, next string) (*url.URL, error) {
	if next == "" {
		return nil, nil
	}
	ref, err := url.Parse(next)
	if err != nil {
		return nil, fmt.Errorf("invalid next page %q: %w", next, err)
	}
	u := current.ResolveReference(ref)
	if u.Scheme != current.Scheme || u.Host != current.Host {
		return nil, fmt.Errorf("pagination points to another origin (%s://%s)", u.Scheme, u.Host)
	}
	return u, nil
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
