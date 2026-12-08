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

// TestDispatchFollowerWaitsOutALongSpinner: an action's spinner owns the
// status line however long it has been up (longer than a toast is read);
// the follower's word about its run waits for the action to end.
func TestDispatchFollowerWaitsOutALongSpinner(t *testing.T) {
	steps := stepFollower(t)
	clocktest.Freeze(t, time.Now().UTC())
	h := newHarness(t)
	h.load()
	h.m.cfg.Dispatches = []config.DispatchConfig{{Name: "dry-run freeze", Repo: infra, Workflow: "window.yml", Ref: "main"}}
	h.m.tp.Pick = func(string, []string) int { return 0 }
	h.m.tp.Confirm = func(string) bool { return true }
	h.key('X')

	h.m.mu.Lock()
	h.m.action, h.m.actionRow = true, identKey(model.Ident{Repo: infra, Number: 101})
	h.m.Flash("approving #101...")
	h.m.statusAt -= 2 * fx.ToastSecs // up for a while
	h.m.mu.Unlock()
	h.gh.Mutate(func() {
		h.gh.FileRuns = map[string][]model.WorkflowRun{"acme/infra:window.yml": {{
			ID: 9, Event: "workflow_dispatch", Status: "completed", Conclusion: "success", CreatedAt: clock.Now(), Actor: model.Actor{Login: "alice"},
		}}}
	})
	steps.step() // finds the run and tries the line
	steps.step() // tries again
	drain(h.m, h.msgs)
	h.m.mu.Lock()
	status, kind := h.m.status, h.m.statusKind
	h.m.mu.Unlock()
	if status != "approving #101..." || kind != "spin" {
		t.Fatalf("the follower spoke over a long spinner: %q (%s)", status, kind)
	}

	h.m.mu.Lock()
	h.m.action = false
	h.m.setStatus("")
	h.m.mu.Unlock()
	steps.finish(h)
	drain(h.m, h.msgs)
	h.m.mu.Lock()
	status, row := h.m.status, h.m.statusRow
	h.m.mu.Unlock()
	if !strings.Contains(status, "run 9 success") || row != "" {
		t.Errorf("after the action: %q (row %q)", status, row)
	}
}
