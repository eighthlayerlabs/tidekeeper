// Command tidekeeper-ghcr applies retention policies to GitHub Container Registry.
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/ghcr"
)

func main() {
	b := cli.Binary{Name: "tidekeeper-ghcr", Providers: []string{"ghcr"}, Adapters: map[string]providers.Factory{"ghcr": ghcr.Factory}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
