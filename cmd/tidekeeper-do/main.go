// Command tidekeeper-do applies retention policies to DigitalOcean Container Registry.
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/digitalocean"
)

func main() {
	b := cli.Binary{Name: "tidekeeper-do", Providers: []string{"digitalocean"}, Adapters: map[string]providers.Factory{"digitalocean": digitalocean.Factory}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
