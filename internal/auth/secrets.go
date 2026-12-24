// Package auth resolves the secrets an authRef points to. Secrets are only ever
// referenced from configuration (environment variable or file); this package
// reads them at the moment a provider client is built and never logs them.
package auth

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/eighthlayerlabs/tidekeeper/internal/config"
)

// maxSecretBytes bounds secret files (certificates, docker config files).
const maxSecretBytes = 1 << 20

// ErrMissing is returned when a required secret is not referenced or is empty.
var ErrMissing = errors.New("secret missing or empty")

// Resolver reads referenced secrets. Relative file paths are resolved against
// BaseDir (the configuration file's directory), as validation does.
type Resolver struct {
	LookupEnv func(string) (string, bool)
	ReadFile  func(string) ([]byte, error)
	BaseDir   string
	// Observe, when set, receives every secret value read, so the logger
	// can redact it wherever it appears.
	Observe func(string)
}

// NewResolver returns a resolver over the real environment and filesystem.
func NewResolver(lookupEnv func(string) (string, bool), baseDir string) Resolver {
	return Resolver{LookupEnv: lookupEnv, ReadFile: readLimited, BaseDir: baseDir}
}

// Secret returns the value referenced by ref. File contents keep their bytes
// except a single trailing newline (editors and `kubectl create secret
// --from-file` commonly add one).
func (r Resolver) Secret(ref config.SecretRef) (string, error) {
	v, err := r.read(ref)
	if err == nil && r.Observe != nil {
		r.Observe(v)
	}
	return v, err
}

func (r Resolver) read(ref config.SecretRef) (string, error) {
	switch {
	case ref.Env != "":
		v, ok := r.LookupEnv(ref.Env)
		if !ok || v == "" {
			return "", fmt.Errorf("environment variable %s: %w", ref.Env, ErrMissing)
		}
		return v, nil
	case ref.File != "":
		b, err := r.ReadFile(r.path(ref.File))
		if err != nil {
			return "", fmt.Errorf("secret file %s: %w", ref.File, err)
		}
		v := strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r")
		if v == "" {
			return "", fmt.Errorf("secret file %s: %w", ref.File, ErrMissing)
		}
		return v, nil
	default:
		return "", ErrMissing
	}
}

// Role returns the secret referenced under role in a.SecretRefs.
func (r Resolver) Role(a config.AuthRef, role string) (string, error) {
	ref, ok := a.SecretRefs[role]
	if !ok {
		return "", fmt.Errorf("secretRefs.%s: %w", role, ErrMissing)
	}
	v, err := r.Secret(ref)
	if err != nil {
		return "", fmt.Errorf("secretRefs.%s: %w", role, err)
	}
	return v, nil
}

// ParamOrRole returns params[name] when set, otherwise the secret under the
// same role (used for user names, which may be either).
func (r Resolver) ParamOrRole(a config.AuthRef, name string) (string, error) {
	if v := a.Params[name]; v != "" {
		return v, nil
	}
	return r.Role(a, name)
}

// File reads a non-secret file (such as a CA bundle) relative to BaseDir.
func (r Resolver) File(p string) ([]byte, error) {
	return r.ReadFile(r.path(p))
}

func (r Resolver) path(p string) string {
	if filepath.IsAbs(p) || r.BaseDir == "" {
		return p
	}
	return filepath.Join(r.BaseDir, p)
}

// readLimited reads at most maxSecretBytes from a file.
func readLimited(p string) ([]byte, error) {
	f, err := os.Open(p) // #nosec G304 -- path comes from the operator's configuration
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxSecretBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxSecretBytes {
		return nil, fmt.Errorf("larger than %d bytes", maxSecretBytes)
	}
	return b, nil
}
