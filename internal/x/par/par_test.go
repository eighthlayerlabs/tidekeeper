package par

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestEachRunsAllWithinLimit(t *testing.T) {
	var inFlight, peak, calls atomic.Int32
	err := Each(context.Background(), 50, 3, func(context.Context, int) error {
		n := inFlight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		calls.Add(1)
		inFlight.Add(-1)
		return nil
	})
	if err != nil || calls.Load() != 50 || peak.Load() > 3 {
		t.Fatalf("err=%v calls=%d peak=%d", err, calls.Load(), peak.Load())
	}
}

func TestEachStopsOnFirstError(t *testing.T) {
	boom := errors.New("boom")
	var calls atomic.Int32
	err := Each(context.Background(), 100, 1, func(_ context.Context, i int) error {
		calls.Add(1)
		if i == 2 {
			return boom
		}
		return nil
	})
	if !errors.Is(err, boom) || calls.Load() > 4 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
}

func TestEachHonoursParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var calls atomic.Int32
	err := Each(ctx, 10, 2, func(context.Context, int) error { calls.Add(1); return nil })
	if !errors.Is(err, context.Canceled) || calls.Load() > 2 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
}

func TestEachZeroWork(t *testing.T) {
	if err := Each(context.Background(), 0, 0, nil); err != nil {
		t.Fatal(err)
	}
}
