package providers

import (
	"fmt"

	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// CheckDigests fails when a provider's API returned a manifest, an index
// child or a subject that is not a well-formed digest. Adapters that build
// manifests from their own API call it, so nothing that is not a digest is
// ever planned (a delete by tag removes the whole manifest).
func CheckDigests(ms []core.Manifest) error {
	for _, m := range ms {
		if err := godigest.Digest(m.Digest).Validate(); err != nil {
			return fmt.Errorf("the registry returned a manifest digest %q: %w", m.Digest, err)
		}
		for _, c := range m.Children {
			if err := godigest.Digest(c).Validate(); err != nil {
				return fmt.Errorf("the registry returned an index child %q of %s: %w", c, m.Digest, err)
			}
		}
		if m.Subject != "" {
			if err := godigest.Digest(m.Subject).Validate(); err != nil {
				return fmt.Errorf("the registry returned a subject %q of %s: %w", m.Subject, m.Digest, err)
			}
		}
	}
	return nil
}
