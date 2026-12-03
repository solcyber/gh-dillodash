package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
)

// TestDispatchTimeoutMayHaveLanded: a dispatch that times out may have
// reached GitHub. "NOT dispatched" would invite a second run of the same
// workflow; the status line says it may have gone and looks for the run.
func TestDispatchTimeoutMayHaveLanded(t *testing.T) {
	h := newHarness(t)
	h.load()
	find, poll := dispatchFindFor, dispatchPollEvery
	dispatchFindFor, dispatchPollEvery = 200*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { dispatchFindFor, dispatchPollEvery = find, poll })
	h.m.cfg.Dispatches = []config.DispatchConfig{
		{Name: "dry-run freeze", Repo: infra, Workflow: "window.yml", Ref: "main"},
		{Name: "close a night", Repo: infra, Event: "window-close"},
	}
	h.gh.Fail["dispatch_workflow"] = &ghapi.Error{Message: "network error: context deadline exceeded"}
	h.gh.Fail["dispatch"] = &ghapi.Error{Message: "network error: context deadline exceeded"}
	h.m.tp.Confirm = func(string) bool { return true }

	h.m.tp.Pick = func(string, []string) int { return 0 }
	h.key('X')
	if got := errText(h); strings.Contains(got, "NOT dispatched") || !strings.Contains(got, "may have been dispatched") {
		t.Errorf("workflow: %q", got)
	}
	time.Sleep(300 * time.Millisecond) // let the follower give up
	h.pump()

	h.m.tp.Pick = func(string, []string) int { return 1 }
	h.key('X')
	if got := errText(h); strings.Contains(got, "NOT dispatched") || !strings.Contains(got, "may have fired") {
		t.Errorf("event: %q", got)
	}
}

// errText reads the status line's error under the model's lock: the
// follower writes it from its own goroutine.
func errText(h *harness) string {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.m.errText
}
