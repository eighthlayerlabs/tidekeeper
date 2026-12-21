// Package clock hides time.Now behind an interface so every time-dependent
// computation can use a fixed reference time in tests (ADR 0017).
package clock

import "time"

// Clock returns the current time.
type Clock interface {
	Now() time.Time
}

// Real is the system clock.
type Real struct{}

// Now returns the current time.
func (Real) Now() time.Time { return time.Now() }

// Fixed always returns the same instant.
type Fixed time.Time

// Now returns the fixed instant.
func (f Fixed) Now() time.Time { return time.Time(f) }

// ReferenceTime returns the run's reference time: now, in UTC, truncated to the second.
func ReferenceTime(c Clock) time.Time {
	return c.Now().UTC().Truncate(time.Second)
}
