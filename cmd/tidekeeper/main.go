// Command tidekeeper is the all-in-one binary: it handles every provider
// (ADR 0004). It lives in the root module until the first SDK-backed adapter
// moves it into its own module (ADR 0029). Providers without a live adapter
// yet can still validate, explain and plan from --inventory-file.
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
)

func main() {
	b := cli.Binary{Name: "tidekeeper", Providers: spec.Names(), Adapters: map[string]providers.Factory{"oci": oci.Factory}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
