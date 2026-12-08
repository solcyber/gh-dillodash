package ui

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/fx"
)

// TestAsideNeverWipesAnError: a message from a goroutine that outlives
// its action (X's run follower) waits while another action's error is
// up, and while a fresh toast is read; it speaks once the line is free.
func TestAsideNeverWipesAnError(t *testing.T) {
	h := newHarness(t)
	h.load()
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	h.m.fail("deployment approval of #101 failed: 422")
	if h.m.aside("info", "run 9 in_progress") || h.m.errText == "" {
		t.Fatalf("aside replaced the error: %q", h.m.errText)
	}
	h.m.errText = ""
	h.m.ok("approved #101")
	if h.m.aside("info", "run 9 in_progress") {
		t.Fatal("aside replaced a fresh toast")
	}
	h.m.statusAt -= fx.ToastSecs
	if !h.m.aside("info", "run 9 in_progress") || h.m.status != "run 9 in_progress" {
		t.Errorf("aside did not speak on a free line: %q", h.m.status)
	}
}
