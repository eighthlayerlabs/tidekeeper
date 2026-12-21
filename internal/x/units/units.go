// Package units parses the size and duration notations used in configuration files.
package units

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// sizeFactors maps explicit, case-sensitive unit suffixes to bytes (ADR 0018).
// Longer suffixes are matched first so "MiB" is not read as "B".
var sizeFactors = []struct {
	suffix string
	factor float64
}{
	{"KiB", 1 << 10},
	{"MiB", 1 << 20},
	{"GiB", 1 << 30},
	{"TiB", 1 << 40},
	{"KB", 1e3},
	{"MB", 1e6},
	{"GB", 1e9},
	{"TB", 1e12},
	{"B", 1},
}

// ErrNoUnit is returned when a size has no unit; bare numbers are ambiguous.
var ErrNoUnit = errors.New("size needs an explicit unit (B, KB, MB, GB, TB, KiB, MiB, GiB, TiB)")

// ParseSize parses values such as "512MiB", "1.5GB" or "100B" into bytes.
func ParseSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	for _, u := range sizeFactors {
		num, ok := strings.CutSuffix(s, u.suffix)
		if !ok {
			continue
		}
		return scaleSize(strings.TrimSpace(num), u.factor, s)
	}
	return 0, fmt.Errorf("%q: %w", s, ErrNoUnit)
}

// scaleSize converts the numeric part and rejects negative, overflowing and
// non-finite values. NaN must be rejected explicitly: it fails every comparison,
// and its conversion to int64 is platform-dependent (0 on arm64, MinInt64 on amd64).
func scaleSize(num string, factor float64, original string) (int64, error) {
	v, err := strconv.ParseFloat(num, 64)
	if err != nil || num == "" || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%q: invalid size number", original)
	}
	if v < 0 {
		return 0, fmt.Errorf("%q: size must be >= 0", original)
	}
	bytes := v * factor
	if bytes > float64(1<<62) {
		return 0, fmt.Errorf("%q: size too large", original)
	}
	return int64(bytes), nil
}

// MiB converts a legacy "MB" value, which the previous tools computed as
// bytes/1024/1024, into bytes (ADR 0018).
func MiB(v float64) int64 {
	return int64(v * (1 << 20))
}

// ParseDuration extends time.ParseDuration with a "d" (24h) unit, e.g. "7d" or
// "1d12h". Negative durations are rejected.
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	days, rest, err := splitDays(s)
	if err != nil {
		return 0, err
	}
	d := time.Duration(days) * 24 * time.Hour
	if rest != "" {
		r, err := time.ParseDuration(rest)
		if err != nil {
			return 0, fmt.Errorf("%q: %w", s, err)
		}
		d += r
	}
	if d < 0 {
		return 0, fmt.Errorf("%q: duration must be >= 0", s)
	}
	return d, nil
}

// splitDays separates a leading "<n>d" component from the remainder.
func splitDays(s string) (int64, string, error) {
	if s == "" {
		return 0, "", errors.New("empty duration")
	}
	i := strings.IndexByte(s, 'd')
	if i < 0 {
		return 0, s, nil
	}
	n, err := strconv.ParseInt(s[:i], 10, 32)
	if err != nil || n < 0 {
		return 0, "", fmt.Errorf("%q: invalid day count", s)
	}
	return n, s[i+1:], nil
}
