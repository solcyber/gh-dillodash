package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock/clocktest"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
)

// TestDispatchTimeoutMayHaveLanded: a dispatch that times out may have
// reached GitHub. "NOT dispatched" would invite a second run of the same
// workflow; the status line says it may have gone and looks for the run.
func TestDispatchTimeoutMayHaveLanded(t *testing.T) {
	find, poll := dispatchFindFor, dispatchPollEvery
	dispatchFindFor, dispatchPollEvery = 200*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { dispatchFindFor, dispatchPollEvery = find, poll })
	steps := stepFollower(t)
	now := clocktest.Freeze(t, time.Now().UTC())
	h := newHarness(t)
	h.load()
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
	// no run shows: past its deadline the follower gives up looking (the
	// error stays up; it waits to say so)
	steps.ready()
	now.Advance(dispatchFindFor + time.Second)
	steps.step()
	reads := fileRunReads(h)
	steps.step()
	if n := fileRunReads(h); n != reads {
		t.Errorf("the follower still reads runs past its deadline: %d reads, then %d", reads, n)
	}
	h.pump()

	h.m.tp.Pick = func(string, []string) int { return 1 }
	h.key('X')
	if got := errText(h); strings.Contains(got, "NOT dispatched") || !strings.Contains(got, "may have fired") {
		t.Errorf("event: %q", got)
	}
}

// fileRunReads is how many times the runs of a workflow file were read.
func fileRunReads(h *harness) int {
	var n int
	h.gh.Mutate(func() { n = h.gh.Reads["file_runs"] })
	return n
}

// errText reads the status line's error under the model's lock: the
// follower writes it from its own goroutine.
func errText(h *harness) string {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.m.errText
}
