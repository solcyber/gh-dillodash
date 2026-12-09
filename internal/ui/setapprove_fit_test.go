package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestAResizeBeforeTheConfirmShowsWithdrawsIt: a resize that lands after
// the fit check, before the confirm is up, still withdraws it.
func TestAResizeBeforeTheConfirmShowsWithdrawsIt(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103, 104)
	inner := h.m.sendFn
	h.m.sendFn = func(msg tea.Msg) {
		if _, ok := msg.(showModalMsg); ok {
			h.msgs <- tea.WindowSizeMsg{Width: 80, Height: 8}
		}
		inner(msg)
	}
	h.key('A')
	if h.m.modal != nil {
		// the check after the show message withdrew it, before any key
		t.Errorf("the clipped confirm is still up: %T", h.m.modal)
		h.key('y')
	}
	if n := len(h.gh.CallsFor("approve")); n != 0 || !strings.Contains(h.m.status, "nothing was posted") {
		t.Fatalf("withdrawn, nothing posted: %d approvals, %q", n, h.m.status)
	}
}

// TestTheRoomOpeningUnderTheConfirmWithdrawsIt: the release window
// opening shrinks the layout with no resize; a set's confirm that no
// longer fits the glass is withdrawn before y can answer it.
func TestTheRoomOpeningUnderTheConfirmWithdrawsIt(t *testing.T) {
	open := false
	h := newHarness(t)
	set, err := workflow.NewSet(nil, windowStub{open: &open})
	if err != nil {
		t.Fatal(err)
	}
	h.m.wf = set
	var ns []int
	h.gh.Mutate(func() {
		lr := h.gh.Open[infra]
		for n := 110; n < 140; n++ {
			p := pr(infra, n, fmt.Sprintf("change %d", n), "bob", false)
			p.HeadRefOid = strings.Repeat("c", 40)
			lr.PRs = append(lr.PRs, p)
			d := *p
			h.gh.PRs[p.Ident()] = &d
			ns = append(ns, n)
		}
		h.gh.Open[infra] = lr
	})
	h.m.Update(tea.WindowSizeMsg{Width: 160, Height: 48})
	h.load()
	h.mark(ns...)
	h.key('A')
	if h.m.modal == nil {
		t.Fatalf("the confirm fits the terminal: %q", h.m.status)
	}
	open = true // the window opens while the question is up
	h.key('y')
	if n := len(h.gh.CallsFor("approve")); n != 0 || !strings.Contains(h.m.status, "nothing was posted") {
		t.Fatalf("withdrawn, nothing posted: %d approvals, %q", n, h.m.status)
	}
}
