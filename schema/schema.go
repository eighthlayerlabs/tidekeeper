// Package schema embeds the configuration JSON Schema, the single source of
// truth for the config file format (validation phase 2, chart values schema).
package schema

import _ "embed"

// ConfigV1 is the JSON Schema (draft 2020-12) of configuration version 1.
//
//go:embed config.v1.schema.json
var ConfigV1 []byte

// ConfigV1ID is the $id of ConfigV1.
const ConfigV1ID = "https://github.com/eighthlayerlabs/tidekeeper/schema/config.v1.schema.json"
