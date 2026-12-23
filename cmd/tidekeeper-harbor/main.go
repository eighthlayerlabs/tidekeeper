// Command tidekeeper-harbor applies retention policies to Harbor and to
// OVHcloud Managed Private Registry (provider: harbor | ovh).
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/cli"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/harbor"
)

func main() {
	b := cli.Binary{Name: "tidekeeper-harbor", Providers: []string{"harbor"}, Adapters: map[string]providers.Factory{"harbor": harbor.Factory}}
	os.Exit(cli.Run(b, os.Args[1:], os.Stdout, os.Stderr))
}
