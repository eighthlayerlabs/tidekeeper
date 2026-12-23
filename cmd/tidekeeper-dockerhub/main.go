// Command tidekeeper-dockerhub applies retention policies to Docker Hub.
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/dockerhub"
)

func main() {
	b := cli.Binary{Name: "tidekeeper-dockerhub", Providers: []string{"dockerhub"}, Adapters: map[string]providers.Factory{"dockerhub": dockerhub.Factory}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
