package logging

import (
	"log/slog"
	"strings"
	"sync"
)

// Redacted replaces any secret value in logs and reports.
const Redacted = "[REDACTED]"

// sensitiveKeyParts mark attribute keys whose values are always redacted.
var sensitiveKeyParts = []string{"password", "secret", "token", "authorization", "credential", "apikey", "api_key", "private"}

// Redactor removes secrets from log attributes: values of sensitive keys, and
// any registered secret value wherever it appears in a string.
type Redactor struct {
	mu      sync.RWMutex
	secrets []string
}

// NewRedactor returns an empty redactor.
func NewRedactor() *Redactor { return &Redactor{} }

// Add registers secret values loaded at runtime (ignores short values that
// would cause false positives everywhere).
func (r *Redactor) Add(values ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range values {
		if len(v) >= 6 {
			r.secrets = append(r.secrets, v)
		}
	}
}

// String redacts registered secrets inside s.
func (r *Redactor) String(s string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, sec := range r.secrets {
		s = strings.ReplaceAll(s, sec, Redacted)
	}
	return s
}

// Attr redacts one attribute.
func (r *Redactor) Attr(a slog.Attr) slog.Attr {
	if sensitiveKey(a.Key) {
		return slog.String(a.Key, Redacted)
	}
	if a.Value.Kind() == slog.KindString {
		return slog.String(a.Key, r.String(a.Value.String()))
	}
	return a
}

func sensitiveKey(k string) bool {
	k = strings.ToLower(k)
	for _, p := range sensitiveKeyParts {
		if strings.Contains(k, p) {
			return true
		}
	}
	return false
}
