// Command tk-seed fills a local test registry with a small demo scenario for
// `make run-local`: repositories demo/web and demo/api with old, recent,
// undated and multi-arch images. Re-running it is harmless (same content,
// same digests; tags are re-pointed).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	ocispec "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/eighthlayerlabs/tidekeeper/test/integration/seed"
)

func main() {
	endpoint := flag.String("endpoint", "localhost:5000", "registry host:port (plain HTTP, anonymous)")
	flag.Parse()
	if err := run(context.Background(), seed.Pusher{Endpoint: *endpoint}); err != nil {
		fmt.Fprintln(os.Stderr, "tk-seed:", err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "tk-seed: demo/web and demo/api seeded on", *endpoint)
}

func run(ctx context.Context, p seed.Pusher) error {
	day := 24 * time.Hour
	now := time.Now().UTC().Truncate(day)
	amd, arm := seed.Platform{OS: "linux", Arch: "amd64"}, seed.Platform{OS: "linux", Arch: "arm64"}
	images := []struct {
		repo, layer string
		age         time.Duration
		tags        []string
	}{
		{"demo/web", "web-1", 120 * day, []string{"v1.0.0"}},
		{"demo/web", "web-2", 60 * day, []string{"v1.1.0"}},
		{"demo/web", "web-3", 10 * day, []string{"v1.2.0", "stable"}},
		{"demo/web", "web-4", 1 * day, []string{"v1.3.0", "latest"}},
		{"demo/web", "web-undated", 0, []string{"nightly"}},
		{"demo/api", "api-1", 90 * day, []string{"main-100"}},
		{"demo/api", "api-2", 45 * day, []string{"main-101"}},
		{"demo/api", "api-3", 2 * day, []string{"main-102"}},
	}
	for _, im := range images {
		created := time.Time{}
		if im.age > 0 {
			created = now.Add(-im.age)
		}
		if _, err := p.Image(ctx, im.repo, created, amd, im.layer, im.tags...); err != nil {
			return err
		}
	}
	a, err := p.Image(ctx, "demo/api", now.Add(-40*day), amd, "api-multi-amd64")
	if err != nil {
		return err
	}
	b, err := p.Image(ctx, "demo/api", now.Add(-40*day), arm, "api-multi-arm64")
	if err != nil {
		return err
	}
	_, err = p.Index(ctx, "demo/api", []ocispec.Descriptor{a, b}, []seed.Platform{amd, arm}, "release-1")
	return err
}
