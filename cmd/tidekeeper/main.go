// Command tidekeeper is the all-in-one binary: it handles every provider
// (ADR 0004). It lives in the root module until the first SDK-backed adapter
// moves it into its own module (ADR 0029).
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/spec"
)

func main() {
	os.Exit(cli.Run(cli.Binary{Name: "tidekeeper", Providers: spec.Names()}, os.Args[1:], os.Stdout, os.Stderr))
}
