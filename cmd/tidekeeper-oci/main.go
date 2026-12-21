// Command tidekeeper-oci applies retention policies to OCI Distribution registries.
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
)

func main() {
	os.Exit(cli.Run(cli.Binary{Name: "tidekeeper-oci", Providers: []string{"oci"}}, os.Args[1:], os.Stdout, os.Stderr))
}
