package providers

import (
	"testing"
	"time"
)

func TestKnownTime(t *testing.T) {
	never := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC) // Harbor's "never pulled"
	for _, in := range []time.Time{{}, never, time.Unix(0, 0)} {
		if !KnownTime(in).IsZero() {
			t.Errorf("%s must be unknown", in)
		}
	}
	at := time.Date(2026, 12, 23, 22, 40, 0, 0, time.FixedZone("x", 3600))
	if got := KnownTime(at); !got.Equal(at) || got.Location() != time.UTC {
		t.Errorf("known dates are kept, in UTC: %s", got)
	}
}
