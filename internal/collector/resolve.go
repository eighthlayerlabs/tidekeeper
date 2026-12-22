package collector

import (
	"context"
	"errors"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/usage"
)

// errNoResolver is the reason recorded when tags cannot be resolved at all.
var errNoResolver = errors.New("no registry access to resolve tags")

// addImage records the digests a container uses (ADR 0024): the digest the
// runtime reports in imageID, the digest written in the image reference,
// and otherwise the digest the tag points to now. A reference that resolves
// to nothing blocks its repository (unresolved).
func (c *collection) addImage(ctx context.Context, w core.UsageRef, image, imageID string) {
	ref, err := usage.ParseReference(image)
	if err != nil {
		// No repository to block: record the raw image so the report shows it,
		// and keep the snapshot usable (the image cannot match any registry).
		c.addUnresolved(usage.Unresolved{Registry: "", Repository: image, Workload: w, Reason: "unparsable image reference: " + err.Error()})
		return
	}
	if !c.relevant(ref.Registry) {
		return
	}
	found := false
	if ref.Digest != "" {
		c.addUse(usage.Use{Registry: ref.Registry, Repository: ref.Repository, Digest: ref.Digest, Tag: ref.Tag, Workload: w})
		found = true
	}
	if d, ok := runtimeDigest(imageID); ok {
		c.addUse(usage.Use{Registry: ref.Registry, Repository: ref.Repository, Digest: d, Tag: ref.Tag, Workload: w})
		found = true
	}
	if !found {
		c.resolveTag(ctx, ref, w)
	}
}

// runtimeDigest extracts the manifest digest from a container status
// imageID ("registry/repo@sha256:…", optionally with a runtime prefix). A
// bare "sha256:…" is an image (config) ID, not a manifest digest, and is
// ignored: treating it as one would protect the wrong digest.
func runtimeDigest(imageID string) (core.Digest, bool) {
	if !strings.Contains(imageID, "@") {
		return "", false
	}
	ref, err := usage.ParseReference(imageID)
	if err != nil || ref.Digest == "" {
		return "", false
	}
	return ref.Digest, true
}

func (c *collection) resolveTag(ctx context.Context, ref usage.Reference, w core.UsageRef) {
	tag := ref.Tag
	if tag == "" {
		tag = "latest"
	}
	r := c.resolve(ctx, ref.Registry, ref.Repository, tag)
	if r.err != nil {
		c.addUnresolved(usage.Unresolved{Registry: ref.Registry, Repository: ref.Repository, Tag: tag, Workload: w, Reason: r.err.Error()})
		return
	}
	c.addUse(usage.Use{Registry: ref.Registry, Repository: ref.Repository, Digest: r.digest, Tag: tag, Workload: w})
}

// resolve caches tag resolutions for the run.
func (c *collection) resolve(ctx context.Context, registry, repo, tag string) resolved {
	key := registry + "/" + repo + ":" + tag
	c.mu.Lock()
	r, ok := c.cache[key]
	c.mu.Unlock()
	if ok {
		return r
	}
	if c.opts.Resolver == nil {
		r = resolved{err: errNoResolver}
	} else {
		d, err := c.opts.Resolver.ResolveTag(ctx, registry, repo, tag)
		r = resolved{digest: d, err: err}
	}
	c.mu.Lock()
	c.cache[key] = r
	c.mu.Unlock()
	return r
}

func (c *collection) relevant(registry string) bool {
	return c.opts.Relevant == nil || c.opts.Relevant(registry)
}

func (c *collection) addUse(u usage.Use) {
	c.mu.Lock()
	c.refs = append(c.refs, u)
	c.mu.Unlock()
}

func (c *collection) addUnresolved(u usage.Unresolved) {
	c.mu.Lock()
	c.unresolved = append(c.unresolved, u)
	c.mu.Unlock()
}
