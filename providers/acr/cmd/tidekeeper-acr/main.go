// Command tidekeeper-acr applies retention policies to Azure Container Registry.
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/providers/acr"
)

func main() {
	b := cli.Binary{Name: "tidekeeper-acr", Providers: []string{"acr"}, Adapters: map[string]providers.Factory{"acr": acr.Factory}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
