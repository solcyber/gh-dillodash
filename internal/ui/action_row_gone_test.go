package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// actOnRow starts an action on the row under the cursor that waits for
// the test, runs between (a refresh landing, say), then lets the action
// read its selection through read and run then. It returns what the
// action read.
func actOnRow(h *harness, between func(), read func(*lockedApp) (workflow.Row, bool), then func(*lockedApp)) (workflow.Row, bool) {
	h.t.Helper()
	gate := make(chan struct{})
	var row workflow.Row
	var ok bool
	app := &lockedApp{m: h.m}
	h.m.mu.Lock()
	h.m.runAction(func() {
		<-gate
		row, ok = read(app)
		if then != nil {
			then(app)
		}
	})
	h.m.mu.Unlock()
	between()
	close(gate)
	h.pump()
	return row, ok
}

// dropPR is a refresh that no longer lists infra#n.
func dropPR(h *harness, n int) func() {
	return func() {
		h.m.mu.Lock()
		defer h.m.mu.Unlock()
		var keep []*model.PR
		for _, p := range h.m.allPRs {
			if p.Number != n {
				keep = append(keep, p)
			}
		}
		h.m.allPRs = keep
		h.m.refilter()
	}
}

// TestAnActionNeverActsOnANeighbor: a key pressed on infra#103 whose
// action reads the selection after a refresh dropped #103 reads no row,
// not the neighbor the cursor moved to, and says #103 left the list.
// The action's own words after that (a "select a row" hint, a cancel)
// do not hide why, and it asks nothing.
func TestAnActionNeverActsOnANeighbor(t *testing.T) {
	for _, c := range []struct {
		name string
		read func(*lockedApp) (workflow.Row, bool)
	}{
		{"Selected", func(a *lockedApp) (workflow.Row, bool) { return a.Selected() }},
		{"pinned", func(a *lockedApp) (workflow.Row, bool) { return a.pinned().Selected() }},
	} {
		name, read := c.name, c.read
		h := newHarness(t)
		setPRs(h, reviews(101, 103, 104)...)
		h.load()
		put(h, "pr", 103, false)
		var asked bool
		row, ok := actOnRow(h, dropPR(h, 103), read, func(a *lockedApp) {
			a.Notice("P promotes a change: select a row in the promote section")
			asked = a.Confirm("approve the row?")
		})
		if ok {
			t.Fatalf("%s: the action read #%d after #103 left the list", name, row.Ident().Number)
		}
		if asked {
			t.Errorf("%s: a question was answered yes for a row that left", name)
		}
		if got := h.m.status; !strings.Contains(got, "infra#103 left the list — nothing done") {
			t.Errorf("%s: status %q", name, got)
		}
		if got := cursorAt(h); got == "" {
			t.Errorf("%s: the cursor still sits on a row for the display", name)
		}
	}
}

// TestAnActionReadsItsRowWhileListed: a refresh that keeps the pressed
// row, or moves the item to another section, leaves the action its row.
func TestAnActionReadsItsRowWhileListed(t *testing.T) {
	h := newHarness(t)
	setPRs(h, reviews(101, 103, 104)...)
	h.load()
	put(h, "pr", 103, false)
	row, ok := actOnRow(h, dropPR(h, 104), func(a *lockedApp) (workflow.Row, bool) { return a.Selected() }, func(a *lockedApp) {
		a.OK("acted on #103")
	})
	if !ok || row.Ident().Number != 103 {
		t.Fatalf("read %v #%d, want #103", ok, row.Ident().Number)
	}
	if got := h.m.status; got != "acted on #103" {
		t.Errorf("the action's own words stand: %q", got)
	}

	// a key pressed off any row: nothing to hold, the action reads as before
	h = newHarness(t)
	setPRs(h, reviews(101)...)
	h.load()
	h.m.mu.Lock()
	h.m.view = ViewDetail
	h.m.mu.Unlock()
	if _, ok := actOnRow(h, func() {}, func(a *lockedApp) (workflow.Row, bool) { return a.Selected() }, nil); !ok {
		t.Error("a detail-view action still reads the list's selection")
	}
}
