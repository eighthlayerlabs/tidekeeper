// Package metrics keeps tidekeeper's run metrics and writes them in the
// Prometheus text exposition format (version 0.0.4), standard library only
// (ADR 0020, 0051).
package metrics

import (
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Kind is a metric type.
type Kind string

// Metric types.
const (
	Counter Kind = "counter"
	Gauge   Kind = "gauge"
)

// Registry holds metric families. The zero value is not usable: call New.
type Registry struct {
	mu       sync.Mutex
	families map[string]*family
}

type family struct {
	help   string
	kind   Kind
	series map[string]float64 // rendered labels -> value
}

// New returns an empty registry.
func New() *Registry { return &Registry{families: map[string]*family{}} }

// Describe declares a family; it must come before Add or Set on it.
func (r *Registry) Describe(name, help string, kind Kind) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.families[name]; !ok {
		r.families[name] = &family{help: help, kind: kind, series: map[string]float64{}}
	}
}

// Add increases a counter; labels are name, value pairs.
func (r *Registry) Add(name string, v float64, labels ...string) {
	r.update(name, Counter, labels, func(old float64) float64 { return old + v })
}

// Set sets a gauge; labels are name, value pairs.
func (r *Registry) Set(name string, v float64, labels ...string) {
	r.update(name, Gauge, labels, func(float64) float64 { return v })
}

func (r *Registry) update(name string, kind Kind, labels []string, f func(float64) float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fam, ok := r.families[name]
	if !ok || fam.kind != kind || len(labels)%2 != 0 {
		panic(fmt.Sprintf("metrics: %s is not a declared %s, or has odd labels", name, kind))
	}
	key := renderLabels(labels)
	fam.series[key] = f(fam.series[key])
}

// renderLabels writes {a="1",b="2"}, sorted by name, values escaped.
func renderLabels(labels []string) string {
	if len(labels) == 0 {
		return ""
	}
	pairs := make([]string, 0, len(labels)/2)
	for i := 0; i < len(labels); i += 2 {
		pairs = append(pairs, labels[i]+`="`+escapeValue(labels[i+1])+`"`)
	}
	slices.Sort(pairs)
	return "{" + strings.Join(pairs, ",") + "}"
}

var valueEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func escapeValue(s string) string { return valueEscaper.Replace(s) }

var helpEscaper = strings.NewReplacer(`\`, `\\`, "\n", `\n`)

// WriteTo writes every family, sorted by name, series sorted by labels.
func (r *Registry) WriteTo(w io.Writer) (int64, error) {
	r.mu.Lock()
	names := make([]string, 0, len(r.families))
	for n := range r.families {
		names = append(names, n)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, n := range names {
		fam := r.families[n]
		if len(fam.series) == 0 {
			continue
		}
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s %s\n", n, helpEscaper.Replace(fam.help), n, fam.kind)
		keys := make([]string, 0, len(fam.series))
		for k := range fam.series {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			b.WriteString(n + k + " " + formatValue(fam.series[k]) + "\n")
		}
	}
	r.mu.Unlock()
	n, err := io.WriteString(w, b.String())
	return int64(n), err
}

func formatValue(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

// Handler serves the registry at any path it is mounted on.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = r.WriteTo(w)
	})
}
