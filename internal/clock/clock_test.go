package clock

import (
	"testing"
	"time"
)

func TestReferenceTimeTruncatesToSecondUTC(t *testing.T) {
	loc := time.FixedZone("x", 3600)
	f := Fixed(time.Date(2026, 12, 17, 10, 0, 0, 999_000_000, loc))
	got := ReferenceTime(f)
	if got != time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC) {
		t.Fatalf("got %v", got)
	}
	if Real.Now(Real{}).IsZero() {
		t.Fatal("real clock returned zero")
	}
}
