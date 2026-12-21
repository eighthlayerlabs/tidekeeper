// Package par runs indexed work with bounded concurrency. It replaces
// golang.org/x/sync/errgroup for the one pattern tidekeeper needs (ADR 0028:
// no dependencies for trivial utilities).
package par

import (
	"context"
	"sync"
)

// Each calls fn(ctx, i) for i in [0, n) with at most limit calls in flight.
// The first error cancels the context passed to the remaining calls and is
// returned; calls not yet started are skipped.
func Each(ctx context.Context, n, limit int, fn func(ctx context.Context, i int) error) error {
	if limit < 1 {
		limit = 1
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var (
		wg   sync.WaitGroup
		once sync.Once
		err  error
		sem  = make(chan struct{}, limit)
	)
	for i := 0; i < n; i++ {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(i int) {
			defer func() { <-sem; wg.Done() }()
			if e := fn(ctx, i); e != nil {
				once.Do(func() { err = e; cancel(e) })
			}
		}(i)
	}
	wg.Wait()
	if err != nil {
		return err
	}
	return context.Cause(ctx)
}
