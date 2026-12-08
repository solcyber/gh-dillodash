package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// movingWorkflow moves the list cursor the moment the core asks it for
// a target: a refresh that lands between two reads of the selection.
type movingWorkflow struct {
	workflow.Base
	move func()
}

func (movingWorkflow) Name() string { return "moving" }
func (w movingWorkflow) DeployTarget(workflow.App) *model.PR {
	w.move()
	return nil
}
func (w movingWorkflow) RunTargets(workflow.App) []workflow.RunTarget {
	w.move()
	return nil
}

// rowOf is the index of the list row holding item number n.
func rowOf(t *testing.T, h *harness, kind string, n int) int {
	t.Helper()
	for i, r := range h.m.rows {
		if r.Kind == kind && r.Ident().Number == n {
			return i
		}
	}
	t.Fatalf("no %s row #%d", kind, n)
	return -1
}

func movingHarness(t *testing.T, to *int) *harness {
	h := newHarness(t)
	h.load()
	set, err := workflow.NewSet(nil, movingWorkflow{move: func() {
		h.m.mu.Lock()
		h.m.selected = *to
		h.m.mu.Unlock()
	}})
	if err != nil {
		t.Fatal(err)
	}
	h.m.wf = set
	return h
}

// TestRunTargetsReadTheSelectionOnce: x lists the runs of the row it was
// pressed on, even when the cursor moves while the workflows answer.
func TestRunTargetsReadTheSelectionOnce(t *testing.T) {
	to := 0
	h := movingHarness(t, &to)
	h.m.selected, to = rowOf(t, h, "pr", 101), rowOf(t, h, "pr", 102)
	h.gh.Runs = map[string][]model.WorkflowRun{strings.Repeat("a", 40): {{ID: 1, Name: "ci", Status: "completed", Conclusion: "success"}}}
	targets := h.m.runTargets(&lockedApp{m: h.m})
	if len(targets) != 1 || !strings.Contains(targets[0].Why, "#101") {
		t.Errorf("targets of the row x was pressed on (#101): %+v", targets)
	}
}

// TestDeployApproveReadsTheSelectionOnce: D on a merged PR acts on that
// PR even when the cursor moves to another row while a workflow answers.
func TestDeployApproveReadsTheSelectionOnce(t *testing.T) {
	to := 0
	h := movingHarness(t, &to)
	h.m.selected, to = rowOf(t, h, "pr", 101), rowOf(t, h, "issue", 7)
	p := h.m.rows[h.m.selected].Item.(*model.PR)
	p.State, p.MergeCommit = "MERGED", &model.MergeCommit{Oid: strings.Repeat("b", 40)}
	h.m.doDeployApprove(&lockedApp{m: h.m})
	got := h.m.status + h.m.errText
	if strings.Contains(got, "select or open one first") || !strings.Contains(got, "#101") {
		t.Errorf("D on merged #101 said %q", got)
	}
}
