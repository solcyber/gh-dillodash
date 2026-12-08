package ui

import (
	"testing"
	"time"
)

// followerSteps holds X's run follower between looks: each step lets it
// take one (a read of the runs, or one try at the status line) and
// returns once it pauses again, so a test asserts what it did, or did not
// do, without sleeping on the wall clock.
type followerSteps struct {
	t      *testing.T
	next   chan time.Time
	paused chan struct{} // one signal per pause; the follower never blocks on it
	held   bool          // the follower is known to be paused
}

// stepFollower swaps the follower's pause for steps. Call it before
// newHarness: the harness waits for the follower when the test ends, and
// only then is the pause put back. The follower still ends on the
// model's context while it is held.
func stepFollower(t *testing.T) *followerSteps {
	t.Helper()
	s := &followerSteps{t: t, next: make(chan time.Time), paused: make(chan struct{}, 1)}
	was := dispatchWait
	dispatchWait = func(time.Duration) <-chan time.Time {
		s.paused <- struct{}{}
		return s.next
	}
	t.Cleanup(func() { dispatchWait = was })
	return s
}

// ready returns once the follower has started and paused before its
// first look: its deadline is set from the clock by then.
func (s *followerSteps) ready() {
	s.t.Helper()
	if !s.held {
		s.waitPaused()
	}
}

// step lets the follower take one look and returns when it has.
func (s *followerSteps) step() {
	s.t.Helper()
	s.ready()
	select {
	case s.next <- time.Time{}:
	case <-time.After(5 * time.Second):
		s.t.Fatal("the run follower is not waiting for its next look")
	}
	s.held = false
	s.waitPaused()
}

// finish lets the follower take its last look: it says its piece and
// ends.
func (s *followerSteps) finish(h *harness) {
	s.t.Helper()
	s.ready()
	select {
	case s.next <- time.Time{}:
	case <-time.After(5 * time.Second):
		s.t.Fatal("the run follower is not waiting for its next look")
	}
	s.held = false
	waitBackground(s.t, h)
}

// waitPaused returns once the follower is paused.
func (s *followerSteps) waitPaused() {
	s.t.Helper()
	select {
	case <-s.paused:
		s.held = true
	case <-time.After(5 * time.Second):
		s.t.Fatal("the run follower never paused")
	}
}

// waitBackground waits for the goroutines that outlive an action (the
// run follower) to end.
func waitBackground(t *testing.T, h *harness) {
	t.Helper()
	done := make(chan struct{})
	go func() { h.m.bg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the run follower never ended")
	}
}
