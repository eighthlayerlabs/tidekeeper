//go:build unix

package lock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/eighthlayerlabs/tidekeeper/internal/apply"
)

// File is the local lock: flock(2) on <Dir>/<Name>.lock. The kernel releases
// it when the process exits, so a crashed run never leaves a stale lock.
type File struct {
	Dir string
}

// Acquire takes the lock without waiting; apply.ErrLocked when held.
func (l File) Acquire(ctx context.Context, provider, endpoint string) (context.Context, func(), error) {
	if err := os.MkdirAll(l.Dir, 0o700); err != nil {
		return nil, nil, err
	}
	path := filepath.Join(l.Dir, Name(provider, endpoint)+".lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- name derived from a hash
	if err != nil {
		return nil, nil, err
	}
	// #nosec G115 -- a file descriptor always fits in an int
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil, fmt.Errorf("%w (%s)", apply.ErrLocked, path)
		}
		return nil, nil, fmt.Errorf("lock %s: %w", path, err)
	}
	// A flock cannot be lost while the process lives: ctx is returned as is.
	return ctx, func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) // #nosec G115 -- see above
		_ = f.Close()
	}, nil
}
