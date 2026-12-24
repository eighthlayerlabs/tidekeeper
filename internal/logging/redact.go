package logging

import (
	"bytes"
	"io"
	"log/slog"
	"reflect"
	"regexp"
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

// credentialPattern matches credentials whose value the redactor may not
// know: an HTTP Authorization value (a registry can echo the header,
// "Basic base64(user:password)", in an error) and JWTs.
var credentialPattern = regexp.MustCompile(`(?i)\b(basic|bearer)\s+[A-Za-z0-9+/=._~-]{8,}|\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`)

// String redacts registered secrets and credential-shaped values inside s.
func (r *Redactor) String(s string) string {
	if r != nil {
		r.mu.RLock()
		for _, sec := range r.secrets {
			s = strings.ReplaceAll(s, sec, Redacted)
		}
		r.mu.RUnlock()
	}
	return credentialPattern.ReplaceAllStringFunc(s, func(m string) string {
		if scheme, _, ok := strings.Cut(m, " "); ok && !strings.HasPrefix(m, "eyJ") {
			return scheme + " " + Redacted
		}
		return Redacted
	})
}

// Struct redacts, in place, every string reachable from ptr (fields,
// slices, map values, pointers): a report is clean before it is hashed or
// written.
func (r *Redactor) Struct(ptr any) {
	redactValue(reflect.ValueOf(ptr), r)
}

func redactValue(v reflect.Value, r *Redactor) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			redactValue(v.Elem(), r)
		}
	case reflect.Struct:
		redactStruct(v, r)
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			redactValue(v.Index(i), r)
		}
	case reflect.Map:
		redactMap(v, r)
	case reflect.String:
		if v.CanSet() {
			v.SetString(r.String(v.String()))
		}
	}
}

func redactStruct(v reflect.Value, r *Redactor) {
	for i := range v.NumField() {
		if v.Type().Field(i).IsExported() {
			redactValue(v.Field(i), r)
		}
	}
}

// redactMap redacts map values (not keys): map values are not addressable,
// so each is copied, redacted and stored back.
func redactMap(v reflect.Value, r *Redactor) {
	for _, k := range v.MapKeys() {
		e := reflect.New(v.Type().Elem()).Elem()
		e.Set(v.MapIndex(k))
		redactValue(e, r)
		v.SetMapIndex(k, e)
	}
}

// Writer redacts what is written through it, line by line (a secret never
// spans lines), so command output and report files are covered as well as
// logs. Flush writes a last line without a newline.
type Writer struct {
	mu  sync.Mutex
	w   io.Writer
	r   *Redactor
	buf []byte
}

// NewWriter returns a redacting writer over w.
func NewWriter(w io.Writer, r *Redactor) *Writer { return &Writer{w: w, r: r} }

// Write buffers p and writes every complete line, redacted.
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	i := bytes.LastIndexByte(w.buf, '\n')
	if i < 0 {
		return len(p), nil
	}
	if _, err := io.WriteString(w.w, w.r.String(string(w.buf[:i+1]))); err != nil {
		return 0, err
	}
	w.buf = append(w.buf[:0], w.buf[i+1:]...)
	return len(p), nil
}

// Flush writes what is left, redacted.
func (w *Writer) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) == 0 {
		return nil
	}
	_, err := io.WriteString(w.w, w.r.String(string(w.buf)))
	w.buf = w.buf[:0]
	return err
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
