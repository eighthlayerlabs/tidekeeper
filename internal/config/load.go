package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"
)

// MaxFileSize bounds configuration files (validation phase 1).
const MaxFileSize = 1 << 20

// LoadError is a phase-1 problem (input: read, parse, duplicates, version).
type LoadError struct {
	Problems []string
}

func (e *LoadError) Error() string {
	return "invalid configuration input: " + strings.Join(e.Problems, "; ")
}

// Document is a configuration file after phase 1: parsed, free of duplicate
// keys and with a supported version, but not yet schema-validated or decoded.
type Document struct {
	Generic any
	Version int
}

// Load reads, parses and strictly decodes a configuration file (phases 1-2
// without the schema; validation uses ReadDocument, ValidateSchema and Decode).
func Load(path string) (*File, error) {
	doc, err := ReadDocument(path)
	if err != nil {
		return nil, err
	}
	return Decode(doc)
}

// ReadDocument performs phase 1 on a file.
func ReadDocument(path string) (*Document, error) {
	data, err := readBounded(path)
	if err != nil {
		return nil, &LoadError{Problems: []string{err.Error()}}
	}
	return ParseDocument(data)
}

// duplicateKeys walks the YAML tree and reports repeated mapping keys with
// their line numbers. yaml.v3 only rejects duplicates when decoding into maps,
// not into nodes, so the check is done here (ADR 0020).
func duplicateKeys(n *yaml.Node, path string) []string {
	var out []string
	if n.Kind == yaml.MappingNode {
		seen := map[string]int{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if line, ok := seen[k.Value]; ok {
				out = append(out, fmt.Sprintf("duplicate key %q at %s (lines %d and %d)", k.Value, displayPath(path), line, k.Line))
			}
			seen[k.Value] = k.Line
			out = append(out, duplicateKeys(n.Content[i+1], path+"."+k.Value)...)
		}
		return out
	}
	for i, c := range n.Content {
		child := path
		if n.Kind == yaml.SequenceNode {
			child = fmt.Sprintf("%s[%d]", path, i)
		}
		out = append(out, duplicateKeys(c, child)...)
	}
	return out
}

func displayPath(p string) string {
	if p == "" {
		return "the top level"
	}
	return strings.TrimPrefix(p, ".")
}

// decodeStrict converts the YAML tree to JSON and decodes it rejecting unknown
// fields, so YAML and JSON files share exactly one decoding path.
func decodeStrict(generic any) (*File, error) {
	raw, err := json.Marshal(generic)
	if err != nil {
		return nil, fmt.Errorf("decode: keys must be strings: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f File
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if dec.More() {
		return nil, errors.New("decode: unexpected trailing content")
	}
	return &f, nil
}

func readBounded(path string) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- the path is the operator's own config file
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, MaxFileSize)
	}
	return data, nil
}

// Parse runs phase 1 and the strict decode on in-memory data (no schema).
func Parse(data []byte) (*File, error) {
	doc, err := ParseDocument(data)
	if err != nil {
		return nil, err
	}
	return Decode(doc)
}

// ParseDocument performs phase 1 on in-memory YAML or JSON (JSON is YAML).
func ParseDocument(data []byte) (*Document, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, &LoadError{Problems: []string{"parse: " + err.Error()}}
	}
	if dups := duplicateKeys(&root, ""); len(dups) > 0 {
		return nil, &LoadError{Problems: dups}
	}
	var generic any
	if err := root.Decode(&generic); err != nil {
		return nil, &LoadError{Problems: []string{"decode: " + err.Error()}}
	}
	v, err := documentVersion(generic)
	if err != nil {
		return nil, &LoadError{Problems: []string{err.Error()}}
	}
	return &Document{Generic: generic, Version: v}, nil
}

// documentVersion reads and checks `version` before any other validation, so an
// unsupported file is reported as such instead of as a pile of schema errors.
func documentVersion(generic any) (int, error) {
	m, ok := generic.(map[string]any)
	if !ok {
		return 0, errors.New("the configuration must be a mapping (object) at the top level")
	}
	v, ok := m["version"].(int)
	if !ok {
		return 0, errors.New("version is missing or not an integer")
	}
	if v != SupportedVersion {
		return v, fmt.Errorf("version %d is not supported by this binary (supports %d)", v, SupportedVersion)
	}
	return v, nil
}

// Decode strictly decodes a phase-1 document into a File.
func Decode(doc *Document) (*File, error) {
	f, err := decodeStrict(doc.Generic)
	if err != nil {
		return nil, &LoadError{Problems: []string{err.Error()}}
	}
	return f, nil
}
