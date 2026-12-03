package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/fx"
)

// TestClockSlowsWhenUnwatched: the hundredths clock holds the frame at
// FrameMS only while somebody watches. Away (the terminal lost focus) or
// idle (no key past idle_after_secs), it shows whole seconds and the loop
// wakes about once a second; focus brings the hundredths back.
func TestClockSlowsWhenUnwatched(t *testing.T) {
	h := newHarness(t)
	h.load()
	motion := fx.Motion // the harness runs still; the clock's hundredths need motion
	fx.Motion = "full"
	t.Cleanup(func() { fx.Motion = motion })
	loc, err := clock.NewLocal("America/New_York", "ET")
	if err != nil {
		t.Fatal(err)
	}
	h.m.mu.Lock()
	h.m.clockLoc = loc
	h.m.fx.Stop("splash")
	h.m.mu.Unlock()

	hundredths := func() bool {
		h.m.mu.Lock()
		defer h.m.mu.Unlock()
		var b strings.Builder
		for _, s := range h.m.clockSegs() {
			b.WriteString(s.Text)
		}
		_, frac, _ := strings.Cut(strings.Fields(b.String())[1], ".")
		return frac != ""
	}
	tick := func() int {
		h.m.mu.Lock()
		defer h.m.mu.Unlock()
		return h.m.tickMS()
	}

	h.m.Update(tea.FocusMsg{})
	if tick() > fx.FrameMS || !hundredths() {
		t.Errorf("watched: tick %dms, hundredths %v", tick(), hundredths())
	}
	h.m.Update(tea.BlurMsg{})
	if tick() <= fx.FrameMS || hundredths() {
		t.Errorf("away: tick %dms, hundredths %v", tick(), hundredths())
	}
	h.m.Update(tea.FocusMsg{})
	if tick() > fx.FrameMS || !hundredths() {
		t.Errorf("back: tick %dms, hundredths %v", tick(), hundredths())
	}
	// idle: focused, no key past idle_after_secs
	h.m.mu.Lock()
	h.m.cfg.Display.IdleAfterSecs = 300
	h.m.lastInput = fx.Now() - 301
	h.m.mu.Unlock()
	if tick() <= fx.FrameMS || hundredths() {
		t.Errorf("idle: tick %dms, hundredths %v", tick(), hundredths())
	}
}
