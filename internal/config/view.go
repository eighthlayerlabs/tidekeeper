package config

import "encoding/json"

// Value is one effective configuration value and the level it came from.
type Value struct {
	Value  any    `json:"value"`
	Origin string `json:"origin"`
}

// View flattens effective settings into "key" -> value+origin, with nested
// safeguards as "safeguards.<key>", for reports and `explain`.
func View(eff Effective) map[string]Value {
	raw, err := json.Marshal(eff.Settings)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	out := map[string]Value{}
	for k, v := range m {
		if nested, ok := v.(map[string]any); ok && k == "safeguards" {
			for nk, nv := range nested {
				out[k+"."+nk] = Value{Value: nv, Origin: eff.Origins[k+"."+nk]}
			}
			continue
		}
		out[k] = Value{Value: v, Origin: eff.Origins[k]}
	}
	return out
}
