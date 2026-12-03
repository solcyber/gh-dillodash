package ui

import "testing"

// TestMovingClearsOnlyTheRowsOwnMessage: moving the cursor cleared every
// status but a spinner, so the first j erased a workflow's "next" step
// ("… now waits for your approval — press D on its row") and a refusal a
// background poll had just shown. Only what an action on the row being
// left said goes.
func TestMovingClearsOnlyTheRowsOwnMessage(t *testing.T) {
	h := newHarness(t, infra, portal)
	h.load()
	h.key('g')
	actionOn := func(msg string, set func(string)) {
		// as runAction does: the action starts on the selected row
		h.m.action = true
		row, _ := h.m.Selected()
		h.m.actionRow = identKey(row.Ident())
		set(msg)
		h.m.action = false
	}

	h.m.next("web-portal#91 now waits for your approval — press D on its row")
	h.key('j')
	if h.m.status == "" {
		t.Error("j erased a workflow's next step")
	}
	h.m.notice("release refused: a gate is blocked") // a background poll's
	h.key('j')
	if h.m.status == "" {
		t.Error("j erased a refusal no action on the row set")
	}
	actionOn("deploy #412 has no jobs yet", h.m.notice)
	if h.m.status == "" {
		t.Fatal("the action's message never showed")
	}
	h.key('j')
	if h.m.status != "" {
		t.Errorf("the message about the row left stayed: %q", h.m.status)
	}
	actionOn("web-portal#91 now waits — press D on its row", h.m.next)
	h.key('k')
	if h.m.status == "" {
		t.Error("an action's next step went with the row")
	}
}
