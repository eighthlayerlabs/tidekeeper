// Package lock serializes runs per registry (ADR 0015). Locally it uses
// flock(2) on a file under $XDG_STATE_HOME/tidekeeper/locks; in Kubernetes
// a Lease (see Lease).
package lock

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
)

// Name is the lock name of a registry: tidekeeper-<10 hex of
// sha256(provider|endpoint)>, the same locally and in Kubernetes.
func Name(provider, endpoint string) string {
	sum := sha256.Sum256([]byte(provider + "|" + endpoint))
	return "tidekeeper-" + hex.EncodeToString(sum[:])[:10]
}

// StateDir returns $XDG_STATE_HOME/tidekeeper/locks, or
// ~/.local/state/tidekeeper/locks.
func StateDir(lookupEnv func(string) (string, bool)) (string, error) {
	if d, ok := lookupEnv("XDG_STATE_HOME"); ok && filepath.IsAbs(d) {
		return filepath.Join(d, "tidekeeper", "locks"), nil
	}
	home, ok := lookupEnv("HOME")
	if !ok || home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", errors.New("cannot locate the state directory: set XDG_STATE_HOME or HOME")
		}
		home = h
	}
	return filepath.Join(home, ".local", "state", "tidekeeper", "locks"), nil
}
