package providers

import (
	"strings"
	"testing"
	"time"

	"github.com/eighthlayerlabs/tidekeeper/internal/core"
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

func TestCheckDigests(t *testing.T) {
	good := core.Digest("sha256:" + strings.Repeat("a", 64))
	for _, m := range []core.Manifest{
		{Digest: "latest"}, {Digest: good, Children: []core.Digest{"v1"}}, {Digest: good, Subject: "sha256:short"},
	} {
		if CheckDigests([]core.Manifest{m}) == nil {
			t.Errorf("%+v must be rejected", m)
		}
	}
	if err := CheckDigests([]core.Manifest{{Digest: good, Children: []core.Digest{good}, Subject: good}}); err != nil {
		t.Error(err)
	}
}
