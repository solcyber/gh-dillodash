package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// setWorld is the harness with two more of bob's and carol's PRs, so a
// set has members to mark.
func setWorld(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.gh.Mutate(func() {
		lr := h.gh.Open[infra]
		for _, p := range []*model.PR{pr(infra, 103, "tighten the bucket policy", "carol", false), pr(infra, 104, "add the queue alarm", "bob", false)} {
			p.HeadRefOid = strings.Repeat(string(rune('0'+p.Number%10)), 40)
			lr.PRs = append(lr.PRs, p)
			d := *p
			h.gh.PRs[p.Ident()] = &d
		}
		h.gh.Open[infra] = lr
	})
	h.load()
	return h
}

func (h *harness) selectPR(n int) {
	h.t.Helper()
	for i, r := range h.m.rows {
		if p, ok := r.Item.(*model.PR); ok && r.Kind == "pr" && p.Number == n && !pinned(r) {
			h.m.selected = i
			return
		}
	}
	h.t.Fatalf("#%d is not listed", n)
}

// mark opens each PR (a mark takes only a head the viewer opened), goes
// back to the list and marks it.
func (h *harness) mark(ns ...int) {
	h.t.Helper()
	for _, n := range ns {
		h.selectPR(n)
		h.named("enter")
		h.key('q')
		h.selectPR(n)
		h.key('m')
	}
}

func TestMarkingRefusesWhatCantBeApproved(t *testing.T) {
	h := setWorld(t)
	h.mark(101)
	if !strings.Contains(h.m.status, "marked #101 at") || !strings.Contains(h.m.status, "1 marked; A approves it") {
		t.Errorf("status after marking: %q", h.m.status)
	}
	if s := h.screen(); !strings.Contains(s, "* #101") {
		t.Errorf("the marked row shows its mark:\n%s", s)
	}
	h.mark(102) // infra-bot's draft
	if len(h.m.marks) != 1 || !strings.Contains(h.m.status, "a draft") {
		t.Errorf("a draft can't be marked: %d marks, %q", len(h.m.marks), h.m.status)
	}
	h.mark(101)
	if len(h.m.marks) != 0 || !strings.Contains(h.m.status, "unmarked #101") {
		t.Errorf("m again unmarks: %d marks, %q", len(h.m.marks), h.m.status)
	}
}

func TestASetApprovesExactlyTheMarkedPRs(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 104)
	h.selectPR(103) // the cursor's row is not in the set
	var asked []string
	h.m.tp.Confirm = func(q string) bool { asked = append(asked, q); return true }
	h.key('A')
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "approve these 2 as alice?") ||
		!strings.Contains(asked[0], "1. #101 at aaaaaaa — review") || !strings.Contains(asked[0], "2. #104 at 4444444 — review") ||
		strings.Contains(asked[0], "#103") {
		t.Fatalf("one confirm listing the two marked PRs: %q", asked)
	}
	calls := h.gh.CallsFor("approve")
	if len(calls) != 2 || calls[0].Number != 101 || calls[0].SHA != strings.Repeat("a", 40) || calls[1].Number != 104 || calls[1].SHA != strings.Repeat("4", 40) {
		t.Fatalf("two reviews, each pinned to its marked head: %+v", calls)
	}
	if len(h.m.marks) != 0 || !strings.Contains(h.m.status, "approved 2 as alice: #101, #104") {
		t.Errorf("the marks clear and the status says what was approved: %d marks, %q", len(h.m.marks), h.m.status)
	}
}

func TestASetCanceledPostsNothing(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	h.m.tp.Confirm = func(string) bool { return false }
	h.key('A')
	if n := len(h.gh.CallsFor("approve")); n != 0 || len(h.m.marks) != 2 {
		t.Errorf("no: nothing posted, the marks stay: %d approvals, %d marks", n, len(h.m.marks))
	}
}

// TestAMovedHeadIsLeftOut: a PR pushed to after it was marked is left
// out, keeps its mark, and the rest of the set goes.
func TestAMovedHeadIsLeftOut(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	moved := strings.Repeat("e", 40)
	h.gh.Mutate(func() { h.gh.PRs[model.Ident{Repo: infra, Number: 101}].HeadRefOid = moved })
	var asked string
	h.m.tp.Confirm = func(q string) bool { asked = q; return true }
	h.key('A')
	if !strings.Contains(asked, "left out: #101 (moved from aaaaaaa to eeeeeee since you marked it") {
		t.Fatalf("the confirm says #101 is left out and why: %q", asked)
	}
	calls := h.gh.CallsFor("approve")
	if len(calls) != 1 || calls[0].Number != 103 {
		t.Fatalf("only #103 is approved: %+v", calls)
	}
	if _, kept := h.m.marks[model.Ident{Repo: infra, Number: 101}]; !kept || len(h.m.marks) != 1 {
		t.Errorf("#101 keeps its mark: %v", h.m.marks)
	}
}

func TestASetStopsAtTheFirstFailure(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103, 104)
	h.gh.Fail["approve"] = &ghapi.Error{Status: 422, Message: "Unprocessable"}
	h.m.tp.Confirm = func(string) bool { return true }
	h.key('A')
	if n := len(h.gh.CallsFor("approve")); n != 0 || !strings.Contains(h.m.errText, "review approval of #101 failed") {
		t.Errorf("the first fails and nothing after it is tried: %d posted, %q", n, h.m.errText)
	}
	if !strings.Contains(h.m.errText, "approved 0 of 3") || !strings.Contains(h.m.errText, "not posted: #103, #104 — still marked") {
		t.Errorf("the failure says what was and wasn't posted: %q", h.m.errText)
	}
	if len(h.m.marks) != 3 {
		t.Errorf("every mark stays for a retry: %d", len(h.m.marks))
	}
}

func TestEscTwiceClearsTheMarks(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	h.named("esc")
	if len(h.m.marks) != 2 || !strings.Contains(h.m.status, "Esc again clears the 2 mark(s)") {
		t.Fatalf("one Esc only asks: %d, %q", len(h.m.marks), h.m.status)
	}
	h.named("esc")
	if len(h.m.marks) != 0 || !strings.Contains(h.m.status, "cleared 2 mark(s)") {
		t.Errorf("the second clears: %d, %q", len(h.m.marks), h.m.status)
	}
}

// TestAInTheDetailIsTheOpenPR: marks change A in the list only; in a
// PR's detail A approves that PR, as always.
func TestAInTheDetailIsTheOpenPR(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 104)
	h.selectPR(103)
	h.named("enter")
	var asked []string
	h.m.tp.Confirm = func(q string) bool { asked = append(asked, q); return true }
	h.key('A')
	if len(asked) != 1 || !strings.Contains(asked[0], "approval of #103") {
		t.Fatalf("the detail's A asks about #103 alone: %q", asked)
	}
	if calls := h.gh.CallsFor("approve"); len(calls) != 1 || calls[0].Number != 103 || len(h.m.marks) != 2 {
		t.Errorf("#103 approved, the marks untouched: %+v, %d marks", calls, len(h.m.marks))
	}
}

func TestAMarkTakesOnlyAHeadYouOpened(t *testing.T) {
	h := setWorld(t)
	h.selectPR(101)
	h.key('m')
	if len(h.m.marks) != 0 || !strings.Contains(h.m.status, "you haven't opened it") {
		t.Fatalf("unopened: no mark, %q", h.m.status)
	}
	h.mark(101)
	if len(h.m.marks) != 1 {
		t.Fatalf("opened, then marked: %d", len(h.m.marks))
	}
	// a push lands after the mark: m takes it again only once opened
	moved := strings.Repeat("e", 40)
	h.setOn101(func(p *model.PR) { p.HeadRefOid = moved })
	h.refreshNow()
	h.selectPR(101)
	h.key('m')
	if got := h.m.marks[model.Ident{Repo: infra, Number: 101}]; got.sha != strings.Repeat("a", 40) || !strings.Contains(h.m.status, "the list shows it at eeeeeee, you opened aaaaaaa") {
		t.Fatalf("the moved head isn't taken unread: mark %q, %q", got, h.m.status)
	}
	h.mark(101)
	if got := h.m.marks[model.Ident{Repo: infra, Number: 101}]; got.sha != moved {
		t.Errorf("opened at the new head, m moves the mark there: %q (%q)", got, h.m.status)
	}
}

// TestASetThatDoesntFitIsRefused: y must never approve a member that is
// off screen.
func TestASetThatDoesntFitIsRefused(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103, 104)
	h.m.Update(tea.WindowSizeMsg{Width: 80, Height: 8})
	asked := 0
	h.m.tp.Confirm = func(string) bool { asked++; return true }
	h.key('A')
	if asked != 0 || len(h.gh.CallsFor("approve")) != 0 || !strings.Contains(h.m.status, "don't fit on one screen") {
		t.Errorf("refused before any question: %d questions, %q", asked, h.m.status)
	}
}
