package collector

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/eighthlayerlabs/tidekeeper/internal/x/fieldpath"
)

// ExtraKind is a custom resource that can run images (extraWorkloadKinds,
// ADR 0005). Paths are parsed when the options are built.
type ExtraKind struct {
	Kind, Group, Version, Resource string
	PodSpecs, Images               []fieldpath.Path
	AllowEmpty                     bool
}

// APIPath is the cluster-wide list path of the resource.
func (e ExtraKind) APIPath() string {
	if e.Group == "" {
		return "/api/" + e.Version + "/" + e.Resource
	}
	return "/apis/" + e.Group + "/" + e.Version + "/" + e.Resource
}

func extraKinds(extra []ExtraKind) []kind {
	out := make([]kind, 0, len(extra))
	for _, e := range extra {
		out = append(out, kind{name: e.Kind, path: e.APIPath(), decode: e.decode})
	}
	return out
}

// decode reads the pod specs and images the paths reach. An object without
// any image fails (unless AllowEmpty), so a wrong path cannot hide usage.
func (e ExtraKind) decode(raw json.RawMessage) (object, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return object{}, err
	}
	var o object
	if m, ok := doc["metadata"].(map[string]any); ok {
		o.meta.Name, _ = m["name"].(string)
		o.meta.Namespace, _ = m["namespace"].(string)
	}
	if o.meta.Name == "" {
		return object{}, errors.New("object without metadata.name")
	}
	if err := e.podSpecs(doc, &o); err != nil {
		return object{}, err
	}
	if err := e.images(doc, &o); err != nil {
		return object{}, err
	}
	if !e.AllowEmpty && len(o.specs) == 0 && len(o.images) == 0 {
		return object{}, fmt.Errorf("%s %s/%s: the configured paths found no image (fix the paths or set allowEmpty)", e.Kind, o.meta.Namespace, o.meta.Name)
	}
	return o, nil
}

func (e ExtraKind) podSpecs(doc map[string]any, o *object) error {
	for _, p := range e.PodSpecs {
		for _, v := range p.Find(doc) {
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			var spec podSpec
			if err := json.Unmarshal(b, &spec); err != nil {
				return fmt.Errorf("%s %s/%s: pod spec: %w", e.Kind, o.meta.Namespace, o.meta.Name, err)
			}
			if err := validSpec(o.meta, &spec); err != nil {
				return err
			}
			o.specs = append(o.specs, &spec)
		}
	}
	return nil
}

func (e ExtraKind) images(doc map[string]any, o *object) error {
	for _, p := range e.Images {
		for _, v := range p.Find(doc) {
			img, ok := v.(string)
			if !ok || img == "" {
				return fmt.Errorf("%s %s/%s: image path found a non-string or empty value", e.Kind, o.meta.Namespace, o.meta.Name)
			}
			o.images = append(o.images, img)
		}
	}
	return nil
}
