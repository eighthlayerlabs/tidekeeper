// Command tidekeeper is the all-in-one binary: it handles every provider
// (ADR 0004) and links every live adapter implemented so far. Providers
// without one can still validate, explain and plan from --inventory-file.
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/digitalocean"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/dockerhub"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/ghcr"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/harbor"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/providers/acr"
	"github.com/eighthlayerlabs/tidekeeper/providers/ecr"
	"github.com/eighthlayerlabs/tidekeeper/providers/gar"
)

func main() {
	b := cli.Binary{Name: "tidekeeper", Providers: spec.Names(), Adapters: map[string]providers.Factory{
		"oci":          oci.Factory,
		"acr":          acr.Factory,
		"harbor":       harbor.Factory,
		"ghcr":         ghcr.Factory,
		"dockerhub":    dockerhub.Factory,
		"digitalocean": digitalocean.Factory,
		"gar":          gar.Factory,
		"ecr":          ecr.Factory,
	}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
