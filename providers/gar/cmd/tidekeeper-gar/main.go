// Command tidekeeper-gar applies retention policies to Google Artifact Registry (and gcr.io on it).
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/providers/gar"
)

func main() {
	b := cli.Binary{Name: "tidekeeper-gar", Providers: []string{"gar"}, Adapters: map[string]providers.Factory{"gar": gar.Factory}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
