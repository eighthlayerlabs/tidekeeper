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

// Load reads, parses and strictly decodes a configuration file.
func Load(path string) (*File, error) {
	data, err := readBounded(path)
	if err != nil {
		return nil, &LoadError{Problems: []string{err.Error()}}
	}
	return Parse(data)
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

// Parse decodes YAML or JSON (JSON is valid YAML) into a File. Duplicate keys
// and unknown fields are errors.
func Parse(data []byte) (*File, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, &LoadError{Problems: []string{"parse: " + err.Error()}}
	}
	if dups := duplicateKeys(&root, ""); len(dups) > 0 {
		return nil, &LoadError{Problems: dups}
	}
	f, err := decodeStrict(&root)
	if err != nil {
		return nil, &LoadError{Problems: []string{err.Error()}}
	}
	if f.Version != SupportedVersion {
		return nil, &LoadError{Problems: []string{fmt.Sprintf("version %d is not supported by this binary (supports %d)", f.Version, SupportedVersion)}}
	}
	return f, nil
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
func decodeStrict(root *yaml.Node) (*File, error) {
	var generic any
	if err := root.Decode(&generic); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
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
