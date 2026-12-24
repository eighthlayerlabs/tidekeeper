// Command tidekeeper is the all-in-one binary: it handles every provider
// (ADR 0004) and links every live adapter implemented so far. Providers
// without one can still validate, explain and plan from --inventory-file.
package main

import (
	"io"
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/digitalocean"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/dockerhub"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/ghcr"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/harbor"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/oci"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
	"github.com/eighthlayerlabs/tidekeeper/internal/wizard"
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
	b.Extra = map[string]cli.Extra{"init": {
		Summary: "configuration assistant: writes a validated configuration and its setup steps",
		Run: func(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
			return wizard.Command("tidekeeper init", args, stdin, stdout, stderr)
		},
	}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
