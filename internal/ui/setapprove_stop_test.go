package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/widgets"
)

// TestASetStopNamesAReviewThatFailedAfterItsCommand: a terraform member
// whose /approve posted but whose review failed is reported when a later
// member stops the set, and is not counted approved.
func TestASetStopNamesAReviewThatFailedAfterItsCommand(t *testing.T) {
	h := tfSetWorld(t, 0)
	h.mark(103, 104)
	h.gh.Fail["approve"] = &ghapi.Error{Status: 422, Message: "Unprocessable"}
	h.m.tp.Confirm = func(string) bool { return true }
	h.key('A')
	if got := h.gh.CallsFor("comment"); len(got) != 1 || got[0].Number != 103 {
		t.Fatalf("the /approve on #103 posted: %+v", got)
	}
	e := h.m.errText
	if !strings.Contains(e, "approved 0 of 2") || !strings.Contains(e, "review approval of #104 failed") {
		t.Errorf("the stop counts nothing approved and names #104: %q", e)
	}
	if !strings.Contains(e, "#103: /approve posted, but its review approval failed") {
		t.Errorf("the stop says #103's command posted and its review failed: %q", e)
	}
}

// TestAShrinkUnderTheSetConfirmWithdrawsIt: y must never approve a member
// the confirm no longer shows; a resize that clips it withdraws it.
func TestAShrinkUnderTheSetConfirmWithdrawsIt(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103, 104)
	h.key('A')
	if _, ok := h.m.modal.(*widgets.Confirm); !ok {
		t.Fatalf("the set's confirm is up: %T (%q)", h.m.modal, h.m.status)
	}
	h.m.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	h.pump()
	if h.m.modal != nil {
		h.key('y')
	}
	if n := len(h.gh.CallsFor("approve")); n != 0 || len(h.m.marks) != 3 {
		t.Fatalf("nothing posted, the marks stay: %d approvals, %d marks", n, len(h.m.marks))
	}
	if !strings.Contains(h.m.status, "nothing was posted") {
		t.Errorf("the notice says nothing was posted: %q", h.m.status)
	}
}
