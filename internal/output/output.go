// Package output renders plans as JSON (the default, ADR 0022), a terminal
// table or Markdown. Everything uses the standard library.
package output

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/eighthlayerlabs/tidekeeper/internal/plan"
)

// Formats.
const (
	FormatJSON     = "json"
	FormatTable    = "table"
	FormatMarkdown = "markdown"
)

// Options control rendering.
type Options struct {
	Format  string
	Pretty  bool // indent JSON
	Verbose bool // table/markdown: list every item, not only changes
}

// Render writes p to w in the requested format.
func Render(w io.Writer, p plan.Plan, o Options) error {
	switch o.Format {
	case "", FormatJSON:
		return renderJSON(w, p, o.Pretty)
	case FormatTable:
		return renderTable(w, p, o.Verbose)
	case FormatMarkdown:
		return renderMarkdown(w, p, o.Verbose)
	default:
		return fmt.Errorf("unknown output format %q (json, table, markdown)", o.Format)
	}
}

// renderJSON writes canonical JSON: encoding/json emits struct fields in
// declaration order and map keys sorted, so output is byte-stable.
func renderJSON(w io.Writer, p plan.Plan, pretty bool) error {
	return writeJSON(w, p, pretty)
}

// JSON writes any report (for example explain --schedules) like the plan.
func JSON(w io.Writer, v any, pretty bool) error { return writeJSON(w, v, pretty) }

// writeJSON encodes any value as one JSON document (indented when pretty).
func writeJSON(w io.Writer, v any, pretty bool) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if pretty {
		enc.SetIndent("", "  ")
	}
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("render json: %w", err)
	}
	_, err := w.Write(buf.Bytes())
	return err
}
