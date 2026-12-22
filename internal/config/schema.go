package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/eighthlayerlabs/tidekeeper/schema"
)

// SchemaError is one phase-2 violation located by a configuration path.
type SchemaError struct {
	Path    string
	Message string
}

var (
	compileOnce sync.Once
	compiled    *jsonschema.Schema
	compileErr  error
)

// configSchema compiles the embedded schema once.
func configSchema() (*jsonschema.Schema, error) {
	compileOnce.Do(func() {
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema.ConfigV1))
		if err != nil {
			compileErr = fmt.Errorf("embedded schema: %w", err)
			return
		}
		c := jsonschema.NewCompiler()
		if err := c.AddResource(schema.ConfigV1ID, doc); err != nil {
			compileErr = fmt.Errorf("embedded schema: %w", err)
			return
		}
		compiled, compileErr = c.Compile(schema.ConfigV1ID)
	})
	return compiled, compileErr
}

// ValidateSchema checks a parsed document (phase 2) and returns every
// violation, sorted by path.
func ValidateSchema(doc *Document) ([]SchemaError, error) {
	sch, err := configSchema()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(doc.Generic)
	if err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	var ve *jsonschema.ValidationError
	if err := sch.Validate(inst); err != nil {
		if !errors.As(err, &ve) {
			return nil, fmt.Errorf("schema: %w", err)
		}
		return leafErrors(ve), nil
	}
	return nil, nil
}

// leafErrors flattens the validation tree into its most specific causes.
func leafErrors(ve *jsonschema.ValidationError) []SchemaError {
	var out []SchemaError
	var walk func(e *jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			out = append(out, SchemaError{Path: pointerToPath(e.InstanceLocation), Message: leafMessage(e)})
			return
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return humanize(dropCollateral(dedupe(out)))
}

// falseSchema is the library's message for a property rejected by
// unevaluatedProperties/additionalProperties.
const falseSchema = "false schema"

// dropCollateral removes "false schema" errors on a property that has more
// specific errors below it: unevaluatedProperties reports a property as
// unknown when its own subschema failed, which would mislead the user.
//
// The same happens to siblings: when one property of an allOf branch fails
// (e.g. rules in settingsProperties), the whole branch yields no
// annotations, so its valid properties (e.g. dryRun) look unknown too. Such
// an error is dropped when the name is declared in the schema and the same
// object has a real error. Validation still fails on that real error, so no
// invalid file passes; a truly unknown field shows up once it is fixed.
func dropCollateral(in []SchemaError) []SchemaError {
	var out []SchemaError
	for _, e := range in {
		if e.Message == falseSchema && (hasErrorsBelow(in, e.Path) || (declaredProperty(e.Path) && siblingFailed(in, e.Path))) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// siblingFailed reports a real (not "unknown field") error elsewhere in the
// object that holds path.
func siblingFailed(errs []SchemaError, path string) bool {
	parent, _ := splitPath(path)
	for _, e := range errs {
		if e.Message != falseSchema && e.Path != path && (strings.HasPrefix(e.Path, parent+".") || parent == "") {
			return true
		}
	}
	return false
}

// splitPath returns the parent path and the last property name.
func splitPath(path string) (string, string) {
	i := strings.LastIndexByte(path, '.')
	if i < 0 {
		return "", path
	}
	return path[:i], path[i+1:]
}

var (
	declaredOnce  sync.Once
	declaredNames map[string]bool
)

// declaredProperty reports whether the last name of path is a property
// declared anywhere in the schema.
func declaredProperty(path string) bool {
	declaredOnce.Do(func() {
		declaredNames = map[string]bool{}
		var doc any
		if json.Unmarshal(schema.ConfigV1, &doc) == nil {
			collectProperties(doc, declaredNames)
		}
	})
	_, name := splitPath(path)
	return declaredNames[name]
}

func collectProperties(v any, names map[string]bool) {
	switch t := v.(type) {
	case map[string]any:
		if props, ok := t["properties"].(map[string]any); ok {
			for k := range props {
				names[k] = true
			}
		}
		for _, c := range t {
			collectProperties(c, names)
		}
	case []any:
		for _, c := range t {
			collectProperties(c, names)
		}
	}
}

func hasErrorsBelow(errs []SchemaError, path string) bool {
	for _, e := range errs {
		if e.Path != path && (strings.HasPrefix(e.Path, path+".") || strings.HasPrefix(e.Path, path+"[")) {
			return true
		}
	}
	return false
}

// humanize rewrites library messages that are correct but cryptic.
func humanize(in []SchemaError) []SchemaError {
	for i, e := range in {
		in[i].Message = friendlyMessage(e)
	}
	return in
}

// oneOfHints names the alternatives of each oneOf in the schema, by path shape.
var oneOfHints = []struct{ suffix, hint string }{
	{".rules[", "set exactly one of keep, delete or strategy"},
	{".usageSources[", "set exactly one of kubernetes, snapshot or external"},
	{".externalUsageSources[", "set exactly one of file, https or oci"},
	{".snapshot", "set exactly one of file, https or oci"},
	{".secretRefs.", "set exactly one of env or file"},
}

func friendlyMessage(e SchemaError) string {
	switch {
	case e.Message == falseSchema:
		return "unknown field"
	case strings.Contains(e.Message, "'oneOf' failed"):
		return oneOfHint(e.Path)
	case strings.Contains(e.Message, "does not match pattern") && strings.Contains(e.Message, "KiB"):
		return "invalid size: use a number with an explicit unit (B, KB, MB, GB, TB, KiB, MiB, GiB, TiB), e.g. 500MiB"
	case strings.Contains(e.Message, "does not match pattern") && strings.Contains(e.Message, "ms|s|m|h"):
		return "invalid duration: use e.g. 7d, 36h or 1d12h"
	}
	return e.Message
}

func oneOfHint(path string) string {
	for _, h := range oneOfHints {
		if strings.Contains(path+".", h.suffix) || strings.Contains(path, h.suffix) {
			return h.hint
		}
	}
	return "must match exactly one of the allowed forms"
}

func dedupe(in []SchemaError) []SchemaError {
	var out []SchemaError
	for i, e := range in {
		if i == 0 || e != in[i-1] {
			out = append(out, e)
		}
	}
	return out
}

// pointerToPath converts ["registries","0","rules"] to "registries[0].rules".
func pointerToPath(loc []string) string {
	var b strings.Builder
	for _, p := range loc {
		if _, err := strconv.Atoi(p); err == nil {
			b.WriteString("[" + p + "]")
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(p)
	}
	if b.Len() == 0 {
		return "(root)"
	}
	return b.String()
}

// leafMessage returns the library's message for a leaf error without its
// location prefix (the path is reported separately).
func leafMessage(e *jsonschema.ValidationError) string {
	msg := e.Error()
	if _, after, ok := strings.Cut(msg, ": "); ok && strings.HasPrefix(msg, "at ") {
		return after
	}
	return msg
}
