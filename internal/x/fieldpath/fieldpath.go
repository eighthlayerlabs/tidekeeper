// Package fieldpath evaluates the small path language of extraWorkloadKinds:
// dot-separated field names, where "name[*]" walks every element of the
// array "name". Example: "spec.workflowSpec.templates[*].container.image".
// It is deliberately tiny (no filters, no recursion): paths are written by
// operators and must be predictable.
package fieldpath

import (
	"fmt"
	"regexp"
	"strings"
)

// Path is a parsed path.
type Path []segment

type segment struct {
	field string
	each  bool // "[*]": iterate the array
}

var segmentRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_-]*)(\[\*\])?$`)

// Parse validates and parses a path.
func Parse(s string) (Path, error) {
	if s == "" {
		return nil, fmt.Errorf("empty path")
	}
	var p Path
	for _, part := range strings.Split(s, ".") {
		m := segmentRe.FindStringSubmatch(part)
		if m == nil {
			return nil, fmt.Errorf("path %q: invalid segment %q (use field or field[*])", s, part)
		}
		p = append(p, segment{field: m[1], each: m[2] != ""})
	}
	return p, nil
}

// Find returns every value the path reaches in v (decoded JSON). Missing
// fields and type mismatches yield no value rather than an error: callers
// decide whether "nothing found" is acceptable.
func (p Path) Find(v any) []any {
	cur := []any{v}
	for _, seg := range p {
		var next []any
		for _, c := range cur {
			obj, ok := c.(map[string]any)
			if !ok {
				continue
			}
			val, ok := obj[seg.field]
			if !ok {
				continue
			}
			if !seg.each {
				next = append(next, val)
				continue
			}
			if arr, ok := val.([]any); ok {
				next = append(next, arr...)
			}
		}
		cur = next
	}
	return cur
}
