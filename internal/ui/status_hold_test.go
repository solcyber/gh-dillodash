package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// statusLine is the screen's status line (second from the bottom).
func statusLine(h *harness) string {
	lines := strings.Split(h.screen(), "\n")
	return lines[len(lines)-2]
}

// TestActionsSpeakOverTheRateLimitHold: GitHub's wall holds the
// refresh, not the actions. An action's spinner, its result and its
// error are shown over the hold; the hold comes back when they are done.
func TestActionsSpeakOverTheRateLimitHold(t *testing.T) {
	h := newHarness(t)
	set, err := workflow.NewSet(nil, rateLimitedWorkflow{until: time.Now().Add(10 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	h.m.wf = set
	h.load()
	if got := statusLine(h); !strings.Contains(got, "refresh paused") {
		t.Fatalf("the hold is not up: %q", got)
	}
	was := fx.Now
	t.Cleanup(func() { fx.Now = was })
	clock := was()
	fx.Now = func() float64 { return clock }

	h.m.Flash("approving #101...")
	if got := statusLine(h); !strings.Contains(got, "approving #101") {
		t.Errorf("the action's spinner is under the hold: %q", got)
	}
	h.m.ok("approved #101")
	if got := statusLine(h); !strings.Contains(got, "approved #101") {
		t.Errorf("the action's result is under the hold: %q", got)
	}
	clock += fx.ToastSecs + 1
	if got := statusLine(h); !strings.Contains(got, "refresh paused") {
		t.Errorf("the hold is not back once the toast is gone: %q", got)
	}
	h.m.fail("review approval of #101 failed")
	if got := statusLine(h); !strings.Contains(got, "approval of #101 failed") {
		t.Errorf("the action's error is under the hold: %q", got)
	}
}
