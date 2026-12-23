// Command tk-seed fills a local test registry with a small demo scenario for
// `make run-local` and `make harbor-up`: repositories demo/web and demo/api
// (-prefix changes demo) with old, recent, undated and multi-arch images. Re-running it is harmless (same content,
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
	endpoint := flag.String("endpoint", "localhost:5000", "registry host:port (plain HTTP)")
	prefix := flag.String("prefix", "demo", "first path segment of the repositories (a Harbor project)")
	flag.Parse()
	// Basic credentials (the local Harbor) come from the environment, not flags.
	p := seed.Pusher{Endpoint: *endpoint, Username: os.Getenv("TK_SEED_USERNAME"), Password: os.Getenv("TK_SEED_PASSWORD")}
	if err := run(context.Background(), p, *prefix); err != nil {
		fmt.Fprintln(os.Stderr, "tk-seed:", err)
		os.Exit(1)
	}
	fmt.Fprintf(os.Stderr, "tk-seed: %[1]s/web and %[1]s/api seeded on %[2]s\n", *prefix, *endpoint)
}

func run(ctx context.Context, p seed.Pusher, prefix string) error {
	day := 24 * time.Hour
	now := time.Now().UTC().Truncate(day)
	amd, arm := seed.Platform{OS: "linux", Arch: "amd64"}, seed.Platform{OS: "linux", Arch: "arm64"}
	images := []struct {
		repo, layer string
		age         time.Duration
		tags        []string
	}{
		{prefix + "/web", "web-1", 120 * day, []string{"v1.0.0"}},
		{prefix + "/web", "web-2", 60 * day, []string{"v1.1.0"}},
		{prefix + "/web", "web-3", 10 * day, []string{"v1.2.0", "stable"}},
		{prefix + "/web", "web-4", 1 * day, []string{"v1.3.0", "latest"}},
		{prefix + "/web", "web-undated", 0, []string{"nightly"}},
		{prefix + "/api", "api-1", 90 * day, []string{"main-100"}},
		{prefix + "/api", "api-2", 45 * day, []string{"main-101"}},
		{prefix + "/api", "api-3", 2 * day, []string{"main-102"}},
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
	a, err := p.Image(ctx, prefix+"/api", now.Add(-40*day), amd, "api-multi-amd64")
	if err != nil {
		return err
	}
	b, err := p.Image(ctx, prefix+"/api", now.Add(-40*day), arm, "api-multi-arm64")
	if err != nil {
		return err
	}
	_, err = p.Index(ctx, prefix+"/api", []ocispec.Descriptor{a, b}, []seed.Platform{amd, arm}, "release-1")
	return err
}
