package harbor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

// Wire types of the Harbor v2.0 API (swagger v2.16.0: Project, Repository,
// Artifact, Tag, Reference).
type (
	project struct {
		Name string `json:"name"`
	}
	repository struct {
		Name      string `json:"name"` // <project>/<name>
		ProjectID int64  `json:"project_id"`
	}
	artifact struct {
		Digest            string            `json:"digest"`
		Size              int64             `json:"size"`
		PushTime          time.Time         `json:"push_time"`
		PullTime          time.Time         `json:"pull_time"`
		MediaType         string            `json:"media_type"`
		ManifestMediaType string            `json:"manifest_media_type"`
		ArtifactType      string            `json:"artifact_type"`
		Annotations       map[string]string `json:"annotations"`
		References        []reference       `json:"references"`
		Tags              []tag             `json:"tags"`
		ExtraAttrs        struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
		} `json:"extra_attrs"`
	}
	reference struct {
		ChildDigest string `json:"child_digest"`
	}
	tag struct {
		Name      string    `json:"name"`
		PushTime  time.Time `json:"push_time"`
		PullTime  time.Time `json:"pull_time"`
		Immutable bool      `json:"immutable"`
	}
)

// imageConfigTypes are the config media types of container images; other
// artifact types (Helm charts, SBOMs…) are reported as artifactType.
var imageConfigTypes = []string{"application/vnd.oci.image.config.v1+json", "application/vnd.docker.container.image.v1+json"}

// ListRepositories returns <project>/<name> for every repository of every
// project the credentials can see.
func (a *Adapter) ListRepositories(ctx context.Context) ([]string, error) {
	var projects []string
	err := a.pages(ctx, "/projects", nil, func(raw json.RawMessage) (int, error) {
		var page []project
		if err := json.Unmarshal(raw, &page); err != nil {
			return 0, err
		}
		for _, p := range page {
			projects = append(projects, p.Name)
		}
		return len(page), nil
	})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range projects {
		err := a.pages(ctx, "/projects/"+url.PathEscape(p)+"/repositories", nil, func(raw json.RawMessage) (int, error) {
			var page []repository
			if err := json.Unmarshal(raw, &page); err != nil {
				return 0, err
			}
			for _, r := range page {
				out = append(out, r.Name)
			}
			return len(page), nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.Sort(out)
	return out, nil
}

// ListManifests lists the artifacts of one repository with their tags and
// immutability. Harbor omits untagged index children from listings, so
// each missing child is fetched by digest: the usage check matches pods
// pinned to a child digest, and that must protect the index.
func (a *Adapter) ListManifests(ctx context.Context, repo string) ([]core.Manifest, error) {
	project, name, err := splitRepository(repo)
	if err != nil {
		return nil, err
	}
	query := url.Values{"with_tag": {"true"}, "with_immutable_status": {"true"}, "with_accessory": {"false"}}
	var arts []artifact
	err = a.pages(ctx, repoPath(project, name, "artifacts"), query, func(raw json.RawMessage) (int, error) {
		var page []artifact
		if err := json.Unmarshal(raw, &page); err != nil {
			return 0, err
		}
		arts = append(arts, page...)
		return len(page), nil
	})
	if errors.Is(err, errNotFound) {
		return nil, fmt.Errorf("%s: %w", repo, providers.ErrRepositoryNotFound)
	}
	if err != nil {
		return nil, err
	}
	if arts, err = a.addChildren(ctx, project, name, arts); err != nil {
		return nil, err
	}
	out := make([]core.Manifest, 0, len(arts))
	for _, art := range arts {
		out = append(out, toManifest(art))
	}
	slices.SortFunc(out, func(x, y core.Manifest) int { return strings.Compare(string(x.Digest), string(y.Digest)) })
	providers.MarkSignatureTags(out)
	return out, nil
}

// addChildren fetches the index children missing from the listing,
// level by level (a child can itself be an index).
func (a *Adapter) addChildren(ctx context.Context, project, name string, arts []artifact) ([]artifact, error) {
	seen := map[string]bool{}
	for _, art := range arts {
		seen[art.Digest] = true
	}
	for i := 0; i < len(arts); i++ {
		for _, ref := range arts[i].References {
			if seen[ref.ChildDigest] {
				continue
			}
			seen[ref.ChildDigest] = true
			var child artifact
			err := a.getJSON(ctx, repoPath(project, name, "artifacts", ref.ChildDigest), url.Values{"with_tag": {"true"}, "with_immutable_status": {"true"}}, &child)
			if errors.Is(err, errNotFound) {
				continue // removed meanwhile: the index records it, the planner skips it
			}
			if err != nil {
				return nil, err
			}
			arts = append(arts, child)
		}
	}
	return arts, nil
}

// toManifest maps a Harbor artifact. Dates are Harbor's own records:
// created is the push time to this Harbor (replication or a re-push resets
// it), updated the latest push of the artifact or any of its tags, and
// lastPulled the artifact's pull time, which HEAD requests and cached
// nodes do not update (docs/providers/harbor.md §3, ADR 0042).
func toManifest(art artifact) core.Manifest {
	m := core.Manifest{
		Digest: core.Digest(art.Digest), MediaType: art.ManifestMediaType, SizeBytes: art.Size,
		Created: known(art.PushTime), Annotations: art.Annotations,
	}
	m.Updated = m.Created
	if t := known(art.PullTime); !t.IsZero() {
		m.LastPulled = &t
	}
	if art.ArtifactType != "" && !slices.Contains(imageConfigTypes, art.ArtifactType) {
		m.ArtifactType = art.ArtifactType
	}
	if art.ExtraAttrs.OS != "" && art.ExtraAttrs.Architecture != "" {
		m.Platform = art.ExtraAttrs.OS + "/" + art.ExtraAttrs.Architecture
	}
	for _, r := range art.References {
		m.Children = append(m.Children, core.Digest(r.ChildDigest))
	}
	if len(m.Children) > 0 {
		m.SizeIsBound = true // the meaning of size for an index is unverified
	}
	addTags(&m, art.Tags)
	return m
}

// addTags attaches the tags; an immutable tag makes the artifact immutable.
func addTags(m *core.Manifest, tags []tag) {
	for _, t := range tags {
		pushed := known(t.PushTime)
		m.Tags = append(m.Tags, core.Tag{Name: t.Name, Created: pushed, Updated: pushed})
		if pushed.After(m.Updated) {
			m.Updated = pushed
		}
		m.Immutable = m.Immutable || t.Immutable
	}
	slices.SortFunc(m.Tags, func(x, y core.Tag) int { return strings.Compare(x.Name, y.Name) })
}

// known maps Harbor's "never" (0001-01-01, seen live for tags never
// pulled) and anything at or before the Unix epoch to unknown (ADR 0034).
func known(t time.Time) time.Time {
	if t.Unix() <= 0 {
		return time.Time{}
	}
	return t.UTC()
}
