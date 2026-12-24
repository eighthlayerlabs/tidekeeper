package usage

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// Reference is a parsed image reference: registry/repository[:tag][@digest].
type Reference struct {
	Registry   string
	Repository string
	Tag        string
	Digest     core.Digest
}

// dockerHub is the canonical registry name for Docker Hub references.
const dockerHub = "docker.io"

// ValidDigest reports whether a string is a well-formed digest, as the OCI
// distribution specification writes it.
func ValidDigest(s string) bool { return digestRe.MatchString(s) }

// ValidTag reports whether a string is a well-formed tag.
func ValidTag(s string) bool { return tagRe.MatchString(s) }

var (
	digestRe = regexp.MustCompile(`^[a-z0-9]+(?:[.+_-][a-z0-9]+)*:[a-zA-Z0-9=_-]{32,}$`)
	tagRe    = regexp.MustCompile(`^[\w][\w.-]{0,127}$`)
	repoRe   = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*$`)
)

// ParseReference parses an image reference as written in a Pod spec or a
// container status imageID. Docker Hub short names are normalised
// ("nginx" -> docker.io/library/nginx).
func ParseReference(s string) (Reference, error) {
	if s == "" || len(s) > 4096 {
		return Reference{}, errors.New("invalid image reference length")
	}
	s = stripRuntimePrefix(s)
	var ref Reference
	name, digest, hasDigest := strings.Cut(s, "@")
	if hasDigest {
		if !digestRe.MatchString(digest) {
			return Reference{}, fmt.Errorf("%q: invalid digest", s)
		}
		ref.Digest = core.Digest(digest)
	}
	name, ref.Tag = splitTag(name)
	if ref.Tag != "" && !tagRe.MatchString(ref.Tag) {
		return Reference{}, fmt.Errorf("%q: invalid tag", s)
	}
	ref.Registry, ref.Repository = splitRegistry(name)
	if !repoRe.MatchString(ref.Repository) {
		return Reference{}, fmt.Errorf("%q: invalid repository name", s)
	}
	return ref, nil
}

// stripRuntimePrefix removes container-runtime prefixes seen in imageID values.
func stripRuntimePrefix(s string) string {
	for _, p := range []string{"docker-pullable://", "docker://"} {
		s = strings.TrimPrefix(s, p)
	}
	return s
}

// splitTag separates ":tag" without confusing it with a registry port.
func splitTag(name string) (string, string) {
	i := strings.LastIndexByte(name, ':')
	if i < 0 || strings.ContainsRune(name[i:], '/') {
		return name, ""
	}
	return name[:i], name[i+1:]
}

// splitRegistry applies the Docker rule: the first path component is a
// registry host if it contains "." or ":" or is "localhost".
func splitRegistry(name string) (string, string) {
	first, rest, ok := strings.Cut(name, "/")
	if ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		return NormalizeRegistry(first), rest
	}
	if !strings.Contains(name, "/") {
		return dockerHub, "library/" + name
	}
	return dockerHub, name
}

// NormalizeRegistry returns the canonical host used to match usage with a
// registry: lower case, no scheme, no trailing slash, Docker Hub aliases unified.
func NormalizeRegistry(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
	h = strings.TrimSuffix(h, "/")
	switch h {
	case "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com":
		return dockerHub
	}
	return h
}
