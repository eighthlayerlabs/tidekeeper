package ecr

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	"github.com/aws/aws-sdk-go-v2/service/ecr/types"
	godigest "github.com/opencontainers/go-digest"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
)

// Delete deletes an image and all its tags by digest (BatchDeleteImage).
// ECR refuses a child still referenced by an index
// (ImageReferencedByManifestList). ImageNotFound is a no-op. Deletion is
// final: ECR has no restore.
func (a *Adapter) Delete(ctx context.Context, repo string, digest core.Digest) (providers.Outcome, error) {
	if err := godigest.Digest(digest).Validate(); err != nil {
		return "", fmt.Errorf("delete %s@%s: %w", repo, digest, err)
	}
	return a.batchDelete(ctx, repo, types.ImageIdentifier{ImageDigest: aws.String(string(digest))}, providers.Deleted)
}

// errLastTag: in ECR, removing an image's last tag deletes the image.
var errLastTag = errors.New("it is the image's last tag, and removing the last tag deletes the image in ECR")

// Untag removes one tag (BatchDeleteImage by tag) only while the image
// keeps another tag: removing the last tag would delete the image, which
// is not an untag. The tags are re-read right before the call; a
// concurrent removal of the other tags remains possible.
func (a *Adapter) Untag(ctx context.Context, repo, tag string) (providers.Outcome, error) {
	if !oci.ValidTag(tag) {
		return "", fmt.Errorf("untag %s:%s: invalid tag", repo, tag)
	}
	d, err := a.describeTag(ctx, repo, tag)
	if errors.Is(err, errTagNotFound) {
		return providers.NoOp, nil
	}
	if err != nil {
		return "", err
	}
	if len(d.ImageTags) < 2 || !slices.Contains(d.ImageTags, tag) {
		return "", fmt.Errorf("untag %s:%s: %w: %w", repo, tag, errLastTag, providers.ErrUnsupported)
	}
	return a.batchDelete(ctx, repo, types.ImageIdentifier{ImageTag: aws.String(tag), ImageDigest: d.ImageDigest}, providers.Untagged)
}

func (a *Adapter) batchDelete(ctx context.Context, repo string, id types.ImageIdentifier, done providers.Outcome) (providers.Outcome, error) {
	out, err := a.api.BatchDeleteImage(ctx, &ecr.BatchDeleteImageInput{
		RegistryId: aws.String(a.account), RepositoryName: aws.String(repo), ImageIds: []types.ImageIdentifier{id},
	})
	if err != nil { // a missing repository is a configuration error, not a no-op
		return "", fmt.Errorf("BatchDeleteImage %s: %w", repo, classify(err))
	}
	if len(out.Failures) == 0 {
		return done, nil
	}
	f := out.Failures[0]
	if f.FailureCode == types.ImageFailureCodeImageNotFound {
		return providers.NoOp, nil
	}
	return "", fmt.Errorf("BatchDeleteImage %s: %s: %s", repo, f.FailureCode, aws.ToString(f.FailureReason))
}

var errTagNotFound = fmt.Errorf("tag: %w", providers.ErrNotFound)

// describeTag resolves a tag through the ECR API (no pull is recorded).
func (a *Adapter) describeTag(ctx context.Context, repo, tag string) (types.ImageDetail, error) {
	out, err := a.api.DescribeImages(ctx, &ecr.DescribeImagesInput{
		RegistryId: aws.String(a.account), RepositoryName: aws.String(repo),
		ImageIds: []types.ImageIdentifier{{ImageTag: aws.String(tag)}},
	})
	var nf *types.ImageNotFoundException
	if errors.As(err, &nf) {
		return types.ImageDetail{}, errTagNotFound
	}
	if err != nil {
		return types.ImageDetail{}, fmt.Errorf("DescribeImages %s:%s: %w", repo, tag, classify(err))
	}
	if len(out.ImageDetails) != 1 {
		return types.ImageDetail{}, errTagNotFound
	}
	return out.ImageDetails[0], nil
}

// Endpoint implements providers.Prober.
func (a *Adapter) Endpoint() providers.Endpoint { return a.reg.Endpoint() }

// Ping implements providers.Prober with a one-item DescribeRepositories,
// which checks the credentials and signature. The SDK does not expose the
// server Date: SigV4 itself fails on a clock skewed by more than about 5
// minutes.
func (a *Adapter) Ping(ctx context.Context) (time.Time, error) {
	_, err := a.api.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RegistryId: aws.String(a.account), MaxResults: aws.Int32(1)})
	if err != nil {
		return time.Time{}, fmt.Errorf("DescribeRepositories: %w", classify(err))
	}
	return time.Time{}, nil
}

// RepositoryExists implements providers.Prober.
func (a *Adapter) RepositoryExists(ctx context.Context, repo string) (bool, error) {
	_, err := a.api.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RegistryId: aws.String(a.account), RepositoryNames: []string{repo}})
	err = classify(err)
	if errors.Is(err, providers.ErrRepositoryNotFound) {
		return false, nil
	}
	return err == nil, err
}

// DeletePermission implements providers.Prober. ECR has no dry run; IAM
// policy simulation needs an extra grant and misses repository policies
// for roles (docs/providers/ecr.md §7), so the answer is "unverifiable".
func (a *Adapter) DeletePermission(context.Context, string) (providers.Permission, string, error) {
	return providers.PermissionUnverifiable, "ECR offers no side-effect-free check of ecr:BatchDeleteImage", nil
}

// ManifestExists implements providers.TagResolver through the Distribution API.
func (a *Adapter) ManifestExists(ctx context.Context, repo string, digest core.Digest) (bool, error) {
	return a.reg.ManifestExists(ctx, repo, digest)
}

// ResolveTag implements providers.TagResolver through DescribeImages.
func (a *Adapter) ResolveTag(ctx context.Context, repo, tag string) (core.Digest, error) {
	d, err := a.describeTag(ctx, repo, tag)
	if err != nil {
		return "", fmt.Errorf("resolve %s:%s: %w", repo, tag, err)
	}
	return core.Digest(aws.ToString(d.ImageDigest)), nil
}

// PushArtifact implements providers.ArtifactStore through the registry
// endpoint (needs ecr:GetAuthorizationToken and push permissions).
func (a *Adapter) PushArtifact(ctx context.Context, repo, tag, mediaType string, data []byte) (core.Digest, error) {
	return a.reg.PushArtifact(ctx, repo, tag, mediaType, data)
}

// FetchArtifact implements providers.ArtifactStore.
func (a *Adapter) FetchArtifact(ctx context.Context, repo, tag, mediaType string, maxBytes int64) ([]byte, core.Digest, error) {
	return a.reg.FetchArtifact(ctx, repo, tag, mediaType, maxBytes)
}
