package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
	"github.com/eighthlayerlabs/tidekeeper/internal/logging"
	"github.com/eighthlayerlabs/tidekeeper/internal/providers/file"
)

// runInventory: validation phases 1-5, then list the registries and write
// the inventory in the --inventory-file format, so a plan can be reproduced
// offline. Exit codes follow plan: 80 if some registries failed, 60 if all did.
func runInventory(b Binary, args []string, rt Runtime) int {
	var c common
	var registry string
	fs := newFlagSet("inventory", rt)
	c.register(fs, rt)
	fs.StringVar(&registry, "registry", "", "list only this registry")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if c.config == "" {
		writeLine(rt.Stderr, "inventory: "+errNoConfig.Error())
		return ExitUsage
	}
	log, err := newLogger(c, rt)
	if err != nil {
		writeLine(rt.Stderr, "inventory: "+err.Error())
		return ExitUsage
	}
	res := validateConfig(b, c, rt, registry)
	if res.Report.Failed() {
		log.Error("configuration is invalid; nothing listed", "exitCode", res.Report.ExitCode)
		_ = writeReport(c, rt, res.Report)
		return res.Report.ExitCode
	}
	listing := listRegistries(rt.context(), b, rt, res.File, filepath.Dir(c.config), registry, log, nil)
	doc := inventoryDocument(listing)
	write := func(w io.Writer) error { return encodeInventory(w, doc, c.pretty) }
	if err := withOutput(c, func(f *os.File) error { return write(f) }, func() error { return write(rt.Stdout) }); err != nil {
		log.Error("cannot write inventory", logging.Err(err))
		return ExitInternal
	}
	return listingExitCode(len(listing.inventories), len(listing.errors))
}

// inventoryDocument orders inventories by registry name for stable output.
func inventoryDocument(l liveListing) file.Document {
	doc := file.Document{Inventories: make([]core.Inventory, 0, len(l.inventories))}
	for _, inv := range l.inventories {
		doc.Inventories = append(doc.Inventories, inv)
	}
	sort.Slice(doc.Inventories, func(i, j int) bool { return doc.Inventories[i].Registry < doc.Inventories[j].Registry })
	return doc
}

func encodeInventory(w io.Writer, doc file.Document, pretty bool) error {
	enc := json.NewEncoder(w)
	if pretty {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(doc)
}

func listingExitCode(ok, failed int) int {
	switch {
	case failed == 0:
		return ExitOK
	case ok > 0:
		return ExitPartial
	default:
		return ExitRegistry
	}
}
