package fx

import (
	"testing"
	"time"
)

// Plain, a countdown cuts to whole seconds (4:59 a moment after 5:00 was
// due, as before subdued mode); subdued, it rounds up to the minute.
func TestCountdownRounding(t *testing.T) {
	t.Cleanup(func() { SetSubdued(false) })
	SetSubdued(false)
	if got := Countdown(299500 * time.Millisecond); got != "4:59" {
		t.Errorf("plain: %q", got)
	}
	SetSubdued(true)
	if got := Countdown(299500 * time.Millisecond); got != "5m" {
		t.Errorf("subdued: %q", got)
	}
}
