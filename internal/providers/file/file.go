// Package file is an offline provider: it reads registry inventories from a
// JSON file instead of a live registry. It backs `plan --inventory-file`
// (planning from an exported inventory; `inventory` writes that format) and
// the CLI tests.
package file

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
)

// maxSize bounds inventory files.
const maxSize = 64 << 20

// Document is the inventory file format: one inventory per registry name.
type Document struct {
	Inventories []core.Inventory `json:"inventories"`
}

// Load reads an inventory file and indexes it by registry name.
func Load(path string) (map[string]core.Inventory, error) {
	f, err := os.Open(path) // #nosec G304 -- operator-provided input file
	if err != nil {
		return nil, fmt.Errorf("open inventory: %w", err)
	}
	defer func() { _ = f.Close() }()
	return Decode(io.LimitReader(f, maxSize))
}

// Decode parses an inventory document; duplicate registries are rejected.
func Decode(r io.Reader) (map[string]core.Inventory, error) {
	var doc Document
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode inventory: %w", err)
	}
	out := make(map[string]core.Inventory, len(doc.Inventories))
	for _, inv := range doc.Inventories {
		if _, dup := out[inv.Registry]; dup {
			return nil, fmt.Errorf("decode inventory: registry %q listed twice", inv.Registry)
		}
		out[inv.Registry] = inv
	}
	return out, nil
}
