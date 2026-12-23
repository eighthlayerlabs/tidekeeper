package ecr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/aws/smithy-go"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
)

const (
	maxPages   = 10000
	pageSize   = 1000
	batchLimit = 100 // BatchGetImage / BatchDeleteImage image IDs per call
	mtDockerML = "application/vnd.docker.distribution.manifest.list.v2+json"
)

// classify maps SDK errors to the provider-independent sentinels.
func classify(err error) error {
	var ae smithy.APIError
	if !errors.As(err, &ae) {
		return err
	}
	switch ae.ErrorCode() {
	case "RepositoryNotFoundException":
		return fmt.Errorf("%w: %w", providers.ErrRepositoryNotFound, err)
	case "AccessDeniedException", "UnrecognizedClientException", "InvalidSignatureException",
		"ExpiredTokenException", "UnauthorizedOperation":
		return fmt.Errorf("%w: %w", providers.ErrDenied, err)
	}
	return err
}

// ListRepositories lists every repository of the registry (account).
func (a *Adapter) ListRepositories(ctx context.Context) ([]string, error) {
	var out []string
	in := &ecr.DescribeRepositoriesInput{RegistryId: aws.String(a.account), MaxResults: aws.Int32(pageSize)}
	for n := 0; ; n++ {
		if n == maxPages {
			return nil, fmt.Errorf("DescribeRepositories: more than %d pages", maxPages)
		}
		page, err := a.api.DescribeRepositories(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("DescribeRepositories: %w", classify(err))
		}
		for _, r := range page.Repositories {
			out = append(out, aws.ToString(r.RepositoryName))
		}
		if aws.ToString(page.NextToken) == "" {
			return out, nil
		}
		in.NextToken = page.NextToken
	}
}

// describeImages returns every image of a repository, archived ones
// included (they are stored, billed and deletable).
func (a *Adapter) describeImages(ctx context.Context, repo string) ([]types.ImageDetail, error) {
	var out []types.ImageDetail
	in := &ecr.DescribeImagesInput{
		RegistryId: aws.String(a.account), RepositoryName: aws.String(repo), MaxResults: aws.Int32(pageSize),
		Filter: &types.DescribeImagesFilter{TagStatus: types.TagStatusAny, ImageStatus: types.ImageStatusFilterAny},
	}
	for n := 0; ; n++ {
		if n == maxPages {
			return nil, fmt.Errorf("DescribeImages: more than %d pages", maxPages)
		}
		page, err := a.api.DescribeImages(ctx, in)
		if err != nil {
			return nil, fmt.Errorf("DescribeImages %s: %w", repo, classify(err))
		}
		out = append(out, page.ImageDetails...)
		if aws.ToString(page.NextToken) == "" {
			return out, nil
		}
		in.NextToken = page.NextToken
	}
}

func isIndex(mt string) bool { return mt == ocispec.MediaTypeImageIndex || mt == mtDockerML }

// ListManifests describes every image (tagged, untagged, referrers) and
// reads the manifests of image indexes for their children. Reading a
// manifest may count as a pull, so the last pull time of indexes is left
// unknown: rules on pull dates never delete an index on ECR's word.
func (a *Adapter) ListManifests(ctx context.Context, repo string) ([]core.Manifest, error) {
	details, err := a.describeImages(ctx, repo)
	if err != nil {
		return nil, err
	}
	ms := make([]core.Manifest, 0, len(details))
	var indexes []string
	for _, d := range details {
		m := toManifest(d)
		if isIndex(m.MediaType) {
			indexes = append(indexes, string(m.Digest))
			m.LastPulled = nil
		}
		ms = append(ms, m)
	}
	children, err := a.indexChildren(ctx, repo, indexes)
	if err != nil {
		return nil, err
	}
	for i := range ms {
		if c, ok := children[ms[i].Digest]; ok {
			ms[i].Children = c
		}
	}
	slices.SortFunc(ms, func(x, y core.Manifest) int { return strings.Compare(string(x.Digest), string(y.Digest)) })
	providers.MarkSignatureTags(ms)
	return ms, nil
}

// toManifest maps an ImageDetail. Dates are ECR's: imagePushedAt for
// created, updated and every tag; lastRecordedPullTime is refreshed at
// least once every 24 hours.
func toManifest(d types.ImageDetail) core.Manifest {
	pushed := known(aws.ToTime(d.ImagePushedAt))
	m := core.Manifest{
		Digest: core.Digest(aws.ToString(d.ImageDigest)), MediaType: aws.ToString(d.ImageManifestMediaType),
		Created: pushed, Updated: pushed, SizeBytes: aws.ToInt64(d.ImageSizeInBytes),
		Subject: core.Digest(aws.ToString(d.SubjectManifestDigest)),
	}
	if at := aws.ToString(d.ArtifactMediaType); at != "" && at != "application/vnd.oci.image.config.v1+json" &&
		at != "application/vnd.docker.container.image.v1+json" {
		m.ArtifactType = at
	}
	if t := known(aws.ToTime(d.LastRecordedPullTime)); !t.IsZero() {
		m.LastPulled = &t
	}
	if isIndex(m.MediaType) {
		m.SizeIsBound = true // ECR reports the largest child's size
	}
	for _, t := range d.ImageTags {
		m.Tags = append(m.Tags, core.Tag{Name: t, Created: pushed, Updated: pushed})
	}
	slices.SortFunc(m.Tags, func(x, y core.Tag) int { return strings.Compare(x.Name, y.Name) })
	return m
}

// indexChildren reads index manifests (BatchGetImage, 100 at a time).
func (a *Adapter) indexChildren(ctx context.Context, repo string, digests []string) (map[core.Digest][]core.Digest, error) {
	out := map[core.Digest][]core.Digest{}
	for start := 0; start < len(digests); start += batchLimit {
		var ids []types.ImageIdentifier
		for _, d := range digests[start:min(start+batchLimit, len(digests))] {
			ids = append(ids, types.ImageIdentifier{ImageDigest: aws.String(d)})
		}
		res, err := a.api.BatchGetImage(ctx, &ecr.BatchGetImageInput{
			RegistryId: aws.String(a.account), RepositoryName: aws.String(repo), ImageIds: ids,
			AcceptedMediaTypes: []string{ocispec.MediaTypeImageIndex, mtDockerML},
		})
		if err != nil {
			return nil, fmt.Errorf("BatchGetImage %s: %w", repo, classify(err))
		}
		for _, f := range res.Failures {
			if f.FailureCode != types.ImageFailureCodeImageNotFound {
				return nil, fmt.Errorf("BatchGetImage %s: %s: %s", repo, f.FailureCode, aws.ToString(f.FailureReason))
			}
		}
		for _, im := range res.Images {
			d, kids, err := parseIndex(im)
			if err != nil {
				return nil, err
			}
			out[d] = kids
		}
	}
	return out, nil
}

func parseIndex(im types.Image) (core.Digest, []core.Digest, error) {
	d := core.Digest(aws.ToString(im.ImageId.ImageDigest))
	var idx struct {
		Manifests []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal([]byte(aws.ToString(im.ImageManifest)), &idx); err != nil {
		return "", nil, fmt.Errorf("index %s: %w", d, err)
	}
	kids := make([]core.Digest, 0, len(idx.Manifests))
	for _, c := range idx.Manifests {
		kids = append(kids, core.Digest(c.Digest))
	}
	return d, kids, nil
}

func known(t time.Time) time.Time {
	if t.Unix() <= 0 {
		return time.Time{}
	}
	return t.UTC()
}
