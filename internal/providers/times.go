package providers

import "time"

// KnownTime maps a provider date to UTC, or to unknown (zero) when it is
// missing or at or before the Unix epoch: providers use 0001-01-01 or
// 1970-01-01 for "never", and unknown dates never match date rules
// (ADR 0034).
func KnownTime(t time.Time) time.Time {
	if t.Unix() <= 0 {
		return time.Time{}
	}
	return t.UTC()
}
