package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// heldItem is a workflow row's item with only an identity.
type heldItem struct{ id model.Ident }

func (p heldItem) Ident() model.Ident { return p.id }

// pressThenSwap starts an action on rows[1] of before, swaps the list
// for after with the cursor at sel (where placeCursor's neighbor rule
// would put it), then lets the action read its selection.
func pressThenSwap(t *testing.T, before, after []workflow.Row, sel int) (workflow.Row, bool, string) {
	t.Helper()
	h := newHarness(t)
	h.load()
	gate := make(chan struct{})
	var row workflow.Row
	var ok bool
	app := &lockedApp{m: h.m}
	h.m.mu.Lock()
	h.m.rows = before
	h.m.selected = 1
	h.m.runAction(func() { <-gate; row, ok = app.Selected() })
	h.m.rows = after
	h.m.selected = sel
	h.m.mu.Unlock()
	close(gate)
	h.pump()
	return row, ok, h.m.status
}

// TestANumberlessRowIsHeld: a row with no number (a release stage row,
// one per repo) that leaves the list refuses the action; it never reads
// the next repo's row the cursor moved to.
func TestANumberlessRowIsHeld(t *testing.T) {
	other := model.Repo{Owner: infra.Owner, Name: "web-portal"}
	hd := workflow.Row{Kind: "header", Item: "releases"}
	a := workflow.Row{Kind: "stage", Item: heldItem{model.Ident{Repo: infra}}}
	b := workflow.Row{Kind: "stage", Item: heldItem{model.Ident{Repo: other}}}
	row, ok, st := pressThenSwap(t, []workflow.Row{hd, a, b}, []workflow.Row{hd, b}, 1)
	if ok {
		t.Fatalf("read %v after the pressed stage row left (status %q)", row.Ident(), st)
	}
	if !strings.Contains(st, "left the list — nothing done") {
		t.Errorf("status %q", st)
	}

	// still listed: the action reads it
	row, ok, _ = pressThenSwap(t, []workflow.Row{hd, a, b}, []workflow.Row{hd, b, a}, 1)
	if !ok || row.Ident().Repo != infra {
		t.Errorf("read %v %v, want the infra stage row", ok, row.Ident())
	}
}

// TestARefusalNeverPrintsAnInternalNumber: rows numbered below zero (a
// promote change, a deployment, a failed run) are not named "#-42".
func TestARefusalNeverPrintsAnInternalNumber(t *testing.T) {
	hd := workflow.Row{Kind: "header", Item: "promote"}
	a := workflow.Row{Kind: "change", Item: heldItem{model.Ident{Repo: infra, Number: -42}}}
	b := workflow.Row{Kind: "change", Item: heldItem{model.Ident{Repo: infra, Number: -43}}}
	_, ok, st := pressThenSwap(t, []workflow.Row{hd, a, b}, []workflow.Row{hd, b}, 1)
	if ok || !strings.Contains(st, "left the list — nothing done") {
		t.Fatalf("refused: %v %q", ok, st)
	}
	if strings.Contains(st, "#-") || strings.Contains(st, "-42") {
		t.Errorf("names an internal number: %q", st)
	}
}

// TestAnActionReadsTheHeadItWasPressedOn: a refresh between the key and
// the action's first read that lists the PR at a new head refuses the
// action, naming both heads; a refresh that keeps the head hands it the
// row as it was at the key.
func TestAnActionReadsTheHeadItWasPressedOn(t *testing.T) {
	push := func(h *harness, head string) func() {
		return func() {
			h.m.mu.Lock()
			defer h.m.mu.Unlock()
			var keep []*model.PR
			for _, p := range h.m.allPRs {
				if p.Number == 103 {
					c := *p
					c.HeadRefOid = head
					c.Title = "change 103, retitled"
					p = &c
				}
				keep = append(keep, p)
			}
			h.m.allPRs = keep
			h.m.refilter()
		}
	}
	read := func(a *lockedApp) (workflow.Row, bool) { return a.Selected() }

	h := newHarness(t)
	prs := reviews(101, 103, 104)
	prs[1].HeadRefOid = "5ee11111"
	setPRs(h, prs...)
	h.load()
	put(h, "pr", 103, false)
	row, ok := actOnRow(h, push(h, "9ushed22"), read, nil)
	if ok {
		p, _ := row.Item.(*model.PR)
		t.Fatalf("the action read #103 at %s after a push", p.HeadRefOid)
	}
	if st := h.m.status; !strings.Contains(st, "#103 moved from 5ee1111 to 9ushed2") || !strings.Contains(st, "nothing done") {
		t.Errorf("status %q", st)
	}

	h = newHarness(t)
	prs = reviews(101, 103, 104)
	prs[1].HeadRefOid = "5ee11111"
	setPRs(h, prs...)
	h.load()
	put(h, "pr", 103, false)
	row, ok = actOnRow(h, push(h, "5ee11111"), read, nil)
	p, _ := row.Item.(*model.PR)
	if !ok || p == nil || p.Title != "change 103" {
		t.Errorf("read %v %+v, want the row as it was at the key", ok, p)
	}
}
