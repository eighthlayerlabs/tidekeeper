// Command tidekeeper-init is the configuration assistant: it asks for the
// provider, registries, retention and authentication, writes a validated
// configuration and the setup steps. It runs on a workstation; the
// runtime binaries do not link it (spec 5.12).
package main

import (
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/wizard"
)

func main() {
	os.Exit(wizard.Command("tidekeeper-init", os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
