// Command tidekeeper is the all-in-one binary: it handles every provider
// (ADR 0004) and links every live adapter implemented so far. Providers
// without one can still validate, explain and plan from --inventory-file.
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/harbor"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/providers/acr"
)

func main() {
	b := cli.Binary{Name: "tidekeeper", Providers: spec.Names(), Adapters: map[string]providers.Factory{
		"oci":    oci.Factory,
		"acr":    acr.Factory,
		"harbor": harbor.Factory,
	}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
