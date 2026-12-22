//go:build !unix

package lock

import (
	"context"
	"errors"
)

// File is unavailable on this platform: apply refuses to run without a lock.
type File struct {
	Dir string
}

// Acquire always fails.
func (File) Acquire(context.Context, string, string) (context.Context, func(), error) {
	return nil, nil, errors.New("local registry lock is not supported on this platform")
}
