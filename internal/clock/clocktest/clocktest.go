// Package clocktest is the one way a test moves clock.Now: Freeze stops
// it at an instant for the rest of the test and puts the previous clock
// back in t.Cleanup, so a failing or early-returning test never leaves the
// next one on a fake time.
//
// The returned Clock is safe for concurrent use: a background goroutine
// (a run follower, the refresh worker) may read it while the test moves it.
package clocktest

import (
	"sync"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
)

// Clock is a stopped clock a test sets or advances.
type Clock struct {
	mu sync.Mutex
	at time.Time
}

// Freeze replaces clock.Now with a Clock stopped at at until t ends, and
// returns it. at is answered as given (its location kept), as the hand
// patches it replaces did. Freezing again in the same test is fine: the
// cleanups run last-in first-out, so the clock from before the first
// Freeze is the one put back. Freeze before starting anything that reads
// clock.Now from its own goroutine (a ui harness, a follower): its
// cleanup must stop that goroutine before this one puts the clock back.
func Freeze(t testing.TB, at time.Time) *Clock {
	t.Helper()
	c := &Clock{at: at}
	prev := clock.Now
	clock.Now = c.Now
	t.Cleanup(func() { clock.Now = prev })
	return c
}

// Now is the clock's instant; it is what clock.Now answers.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

// Set moves the clock to at.
func (c *Clock) Set(at time.Time) {
	c.mu.Lock()
	c.at = at
	c.mu.Unlock()
}

// Advance moves the clock d forward (back, for a negative d).
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.at = c.at.Add(d)
	c.mu.Unlock()
}
