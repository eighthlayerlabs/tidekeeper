// Command tidekeeper-ecr applies retention policies to Amazon ECR private registries.
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/providers/ecr"
)

func main() {
	b := cli.Binary{Name: "tidekeeper-ecr", Providers: []string{"ecr"}, Adapters: map[string]providers.Factory{"ecr": ecr.Factory}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
