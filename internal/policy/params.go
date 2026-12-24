package policy

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/x/units"
)

// params reads typed legacy strategy parameters and tracks which were used so
// unknown keys are reported instead of silently ignored.
type params struct {
	raw      map[string]any
	used     map[string]bool
	path     string
	strategy string
}

// lookup returns the first present key among names.
func (p *params) lookup(names ...string) (string, any, bool) {
	if p.used == nil {
		p.used = map[string]bool{}
	}
	for _, n := range names {
		if v, ok := p.raw[n]; ok {
			p.used[n] = true
			return n, v, true
		}
	}
	return "", nil, false
}

func (p *params) missing(names ...string) error {
	return fieldErr(p.path, "strategy %s requires parameter %s", p.strategy, names[0])
}

func (p *params) str(names ...string) (string, error) {
	n, v, ok := p.lookup(names...)
	if !ok {
		return "", p.missing(names...)
	}
	s, isStr := v.(string)
	if !isStr || s == "" {
		return "", fieldErr(p.path+"."+n, "must be a non-empty string")
	}
	return s, nil
}

func (p *params) strings(names ...string) ([]string, error) {
	n, v, ok := p.lookup(names...)
	if !ok {
		return nil, p.missing(names...)
	}
	list, isList := v.([]any)
	if !isList || len(list) == 0 {
		return nil, fieldErr(p.path+"."+n, "must be a non-empty list of strings")
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		s, isStr := item.(string)
		if !isStr {
			return nil, fieldErr(p.path+"."+n, "must be a list of strings")
		}
		out = append(out, s)
	}
	return out, nil
}

// integer accepts JSON numbers that are whole and >= 0.
func (p *params) integer(names ...string) (int, error) {
	n, v, ok := p.lookup(names...)
	if !ok {
		return 0, p.missing(names...)
	}
	f, isNum := v.(float64)
	if !isNum || f < 0 || f != math.Trunc(f) || f > math.MaxInt32 {
		return 0, fieldErr(p.path+"."+n, "must be a whole number >= 0")
	}
	return int(f), nil
}

// mib converts a legacy "MB" (really MiB, ADR 0018) value to a size string in bytes.
func (p *params) mib(names ...string) (string, error) {
	n, v, ok := p.lookup(names...)
	if !ok {
		return "", p.missing(names...)
	}
	f, isNum := v.(float64)
	if !isNum || f < 0 {
		return "", fieldErr(p.path+"."+n, "must be a number >= 0")
	}
	return fmt.Sprintf("%dB", units.MiB(f)), nil
}

// date normalises a legacy date to RFC 3339.
func (p *params) date(names ...string) (string, error) {
	s, err := p.str(names...)
	if err != nil {
		return "", err
	}
	for _, layout := range legacyDateLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC().Format(time.RFC3339), nil
		}
	}
	return "", fieldErr(p.path+"."+names[0], "invalid date %q", s)
}

// unused reports parameters that the strategy did not consume.
func (p *params) unused() error {
	var extra []string
	for k := range p.raw {
		if !p.used[k] {
			extra = append(extra, k)
		}
	}
	if len(extra) == 0 {
		return nil
	}
	slices.Sort(extra)
	return fieldErr(p.path, "unknown parameters for %s: %v", p.strategy, extra)
}

// tagPattern reads a prefix/suffix/regex parameter. A plain string maps to the
// equivalent selector field (go/ semantics). A list, as rr/ accepted, means
// "any of" and becomes one alternation regex built by anyOf.
func (p *params) tagPattern(name string, anyOf func([]string) string, single func(string) SelectorSpec) (SelectorSpec, error) {
	_, v, ok := p.lookup(name)
	if !ok {
		return SelectorSpec{}, p.missing(name)
	}
	if s, isStr := v.(string); isStr && s != "" {
		return single(s), nil
	}
	list, err := p.strings(name)
	if err != nil {
		return SelectorSpec{}, err
	}
	return SelectorSpec{TagRegex: anyOf(list)}, nil
}

// legacyRegexAny emulates Python's re.match (anchored at the start) for each pattern.
func legacyRegexAny(patterns []string) string {
	return "^(?:" + strings.Join(patterns, ")|^(?:") + ")"
}

func legacyPrefixAny(prefixes []string) string {
	return "^(?:" + quoteAll(prefixes) + ")"
}

func legacySuffixAny(suffixes []string) string {
	return "(?:" + quoteAll(suffixes) + ")$"
}

func quoteAll(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = regexp.QuoteMeta(s)
	}
	return strings.Join(q, "|")
}
