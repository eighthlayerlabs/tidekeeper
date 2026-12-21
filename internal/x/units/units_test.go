package units

import (
	"errors"
	"testing"
	"time"
)

func TestParseSize(t *testing.T) {
	tests := []struct {
		in      string
		want    int64
		wantErr bool
	}{
		{"0B", 0, false},
		{"100B", 100, false},
		{"1KB", 1000, false},
		{"1KiB", 1024, false},
		{"1.5GB", 1_500_000_000, false},
		{"16.51MiB", 17311989, false},
		{" 2 MiB ", 2 << 20, false},
		{"1TiB", 1 << 40, false},
		{"100", 0, true},
		{"100mb", 0, true},
		{"-1MB", 0, true},
		{"MB", 0, true},
		{"abcMB", 0, true},
		{"99999999TiB", 0, true},
		{"NaNMB", 0, true}, // regression: accepted, and negative on amd64
		{"InfB", 0, true},
		{"-InfB", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseSize(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("got %d, want %d", got, tt.want)
			}
		})
	}
}

func TestParseSizeNoUnitError(t *testing.T) {
	if _, err := ParseSize("42"); !errors.Is(err, ErrNoUnit) {
		t.Fatalf("want ErrNoUnit, got %v", err)
	}
}

func TestMiBMatchesLegacySemantics(t *testing.T) {
	// The legacy tests used mb(v) = v*1024*1024.
	v := 16.51
	if got, want := MiB(v), int64(v*1024*1024); got != want {
		t.Fatalf("got %d, want %d", got, want)
	}
}

func TestParseDuration(t *testing.T) {
	tests := []struct {
		in      string
		want    time.Duration
		wantErr bool
	}{
		{"7d", 7 * 24 * time.Hour, false},
		{"0d", 0, false},
		{"1d12h", 36 * time.Hour, false},
		{"24h", 24 * time.Hour, false},
		{"90m", 90 * time.Minute, false},
		{"", 0, true},
		{"-1d", 0, true},
		{"xd", 0, true},
		{"1d-48h", 0, true},
		{"7days", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseDuration(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func FuzzParseSize(f *testing.F) {
	for _, s := range []string{"1MiB", "1.5GB", "0B", "-1KB", "1e309TB", "NaNMB"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		v, err := ParseSize(s)
		if err == nil && v < 0 {
			t.Fatalf("negative size %d for %q", v, s)
		}
	})
}

func FuzzParseDuration(f *testing.F) {
	for _, s := range []string{"7d", "1d12h", "90m", "-1d", "d"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := ParseDuration(s)
		if err == nil && d < 0 {
			t.Fatalf("negative duration %v for %q", d, s)
		}
	})
}
