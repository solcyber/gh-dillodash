package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/clock/clocktest"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestDispatchFollowerSpeaksAside: X's run follower outlives the action
// that dispatched. What it says never replaces a later action's spinner
// (it waits for the line) and never names that action's row.
func TestDispatchFollowerSpeaksAside(t *testing.T) {
	find, poll := dispatchFindFor, dispatchPollEvery
	dispatchFindFor, dispatchPollEvery = 2*time.Second, 10*time.Millisecond
	t.Cleanup(func() { dispatchFindFor, dispatchPollEvery = find, poll })
	steps := stepFollower(t)
	clocktest.Freeze(t, time.Now().UTC()) // the follower's deadline moves only when the test says
	h := newHarness(t)
	h.load()
	h.m.cfg.Dispatches = []config.DispatchConfig{{Name: "dry-run freeze", Repo: infra, Workflow: "window.yml", Ref: "main"}}
	h.m.tp.Pick = func(string, []string) int { return 0 }
	h.m.tp.Confirm = func(string) bool { return true }
	h.key('X')

	// a later action, on #101, has its spinner up
	h.m.mu.Lock()
	h.m.action, h.m.actionRow = true, identKey(model.Ident{Repo: infra, Number: 101})
	h.m.Flash("approving #101...")
	h.m.mu.Unlock()
	h.gh.Mutate(func() {
		h.gh.FileRuns = map[string][]model.WorkflowRun{"acme/infra:window.yml": {{
			ID: 9, Event: "workflow_dispatch", Status: "completed", Conclusion: "failure", CreatedAt: clock.Now(), Actor: model.Actor{Login: "alice"},
		}}}
	})
	steps.step() // the follower finds the run, and tries the line
	drain(h.m, h.msgs)
	h.m.mu.Lock()
	status, kind, errText := h.m.status, h.m.statusKind, h.m.errText
	h.m.mu.Unlock()
	if status != "approving #101..." || kind != "spin" || errText != "" {
		t.Fatalf("the follower spoke over the action's spinner: status %q (%s), err %q", status, kind, errText)
	}

	// the action ends with its own result: the follower waits while it
	// is read, then says the run's end, about no row
	h.m.mu.Lock()
	h.m.action = false
	h.m.ok("approved #101")
	h.m.mu.Unlock()
	steps.step() // it tries the line again while the result is read
	drain(h.m, h.msgs)
	h.m.mu.Lock()
	status = h.m.status
	h.m.statusAt -= fx.ToastSecs // read: the line is free
	h.m.mu.Unlock()
	if status != "approved #101" {
		t.Fatalf("the follower replaced the action's result while it was read: %q", status)
	}
	steps.finish(h) // the line is free: it says the run's end and stops
	drain(h.m, h.msgs)
	h.m.mu.Lock()
	errText, row := h.m.errText, h.m.statusRow
	h.m.mu.Unlock()
	if !strings.Contains(errText, "run 9 failure") {
		t.Fatalf("the follower never said the run's end: err %q", errText)
	}
	if row != "" {
		t.Errorf("the follower's message is tagged with row %q", row)
	}
}
