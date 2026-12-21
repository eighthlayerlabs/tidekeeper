package config

import (
	"bytes"
	"encoding/json"
	"fmt"

	"go.yaml.in/yaml/v3"
)

// LoadClusters reads a clustersFrom file: a YAML or JSON list of clusters,
// decoded with the same strictness as the main file.
func LoadClusters(path string) ([]Cluster, error) {
	data, err := readBounded(path)
	if err != nil {
		return nil, err
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if dups := duplicateKeys(&root, ""); len(dups) > 0 {
		return nil, fmt.Errorf("%s: %s", path, dups[0])
	}
	var generic any
	if err := root.Decode(&generic); err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	raw, err := json.Marshal(generic)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var out []Cluster
	if err := dec.Decode(&out); err != nil {
		return nil, fmt.Errorf("decode %s: want a list of clusters: %w", path, err)
	}
	return out, nil
}
