package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// changePR edits PR n as GitHub has it: its detail, and its list row
// unless unlist drops that row (it left the list).
func changePR(h *harness, n int, unlist bool, fn func(p *model.PR)) {
	h.t.Helper()
	h.gh.Mutate(func() {
		lr := h.gh.Open[infra]
		var kept []*model.PR
		for _, p := range lr.PRs {
			switch {
			case p.Number != n:
				kept = append(kept, p)
			case !unlist:
				fn(p)
				kept = append(kept, p)
			}
		}
		lr.PRs = kept
		h.gh.Open[infra] = lr
		if d := h.gh.PRs[model.Ident{Repo: infra, Number: n}]; d != nil {
			fn(d)
		}
	})
}

func markedNumbers(h *harness) map[int]bool {
	out := map[int]bool{}
	for id := range h.m.marks {
		out[id.Number] = true
	}
	return out
}

// TestAMergedMarkOffTheListIsDropped: a marked PR merged elsewhere leaves
// the list; A still reads it, names it, and drops its mark.
func TestAMergedMarkOffTheListIsDropped(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	changePR(h, 103, true, func(p *model.PR) { p.State = "MERGED" })
	h.refreshNow()
	var asked string
	h.m.tp.Confirm = func(q string) bool { asked = q; return true }
	h.key('A')
	if !strings.Contains(asked, "#101 at aaaaaaa — review") || !strings.Contains(asked, "left out: #103 (it is merged") {
		t.Fatalf("the confirm names #103 and why it is out: %q", asked)
	}
	if calls := h.gh.CallsFor("approve"); len(calls) != 1 || calls[0].Number != 101 {
		t.Errorf("only #101 is approved: %+v", calls)
	}
	if len(h.m.marks) != 0 || strings.Contains(h.m.status, "still marked") {
		t.Errorf("no mark is left, and none is said to be: %v, %q", h.m.marks, h.m.status)
	}
}

// TestOnlyMarksOffTheListClearThemselves: when the only mark is a PR
// that merged off the list, A says so and drops it, so A is A again.
func TestOnlyMarksOffTheListClearThemselves(t *testing.T) {
	h := setWorld(t)
	h.mark(103)
	changePR(h, 103, true, func(p *model.PR) { p.State = "MERGED" })
	h.refreshNow()
	asked := 0
	h.m.tp.Confirm = func(string) bool { asked++; return true }
	h.key('A')
	if asked != 0 || !strings.Contains(h.m.status, "#103 (it is merged") {
		t.Fatalf("nothing to ask, and #103 is named: %d questions, %q", asked, h.m.status)
	}
	if len(h.m.marks) != 0 {
		t.Errorf("the merged mark is dropped: %v", h.m.marks)
	}
}

// TestAnOpenMarkOffTheListIsLeftOut: an open PR that left the list is
// not approved unseen; its mark stays and the status counts it.
func TestAnOpenMarkOffTheListIsLeftOut(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	changePR(h, 103, true, func(*model.PR) {})
	h.refreshNow()
	var asked string
	h.m.tp.Confirm = func(q string) bool { asked = q; return true }
	h.key('A')
	if !strings.Contains(asked, "left out: #103 (not in the list") {
		t.Fatalf("the confirm says #103 is out and why: %q", asked)
	}
	if calls := h.gh.CallsFor("approve"); len(calls) != 1 || calls[0].Number != 101 {
		t.Errorf("only #101 is approved: %+v", calls)
	}
	if got := markedNumbers(h); !got[103] || len(got) != 1 || !strings.Contains(h.m.status, "still marked: #103 (not in the list)") {
		t.Errorf("#103 keeps its mark and the status says so: %v, %q", got, h.m.status)
	}
}

// TestAMarkYouAlreadyApprovedIsDropped: approved alone after it was
// marked, a PR has nothing left for the set: its mark goes.
func TestAMarkYouAlreadyApprovedIsDropped(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	h.m.tp.Confirm = func(string) bool { return true }
	h.selectPR(101)
	h.named("enter")
	h.key('A') // the detail's A: #101 alone
	h.key('q')
	var asked string
	h.m.tp.Confirm = func(q string) bool { asked = q; return true }
	h.key('A')
	if !strings.Contains(asked, "left out: #101 (already approved by you for this head") {
		t.Fatalf("#101 is out: %q", asked)
	}
	if len(h.m.marks) != 0 || strings.Contains(h.m.status, "still marked") {
		t.Errorf("no mark is left, and none is said to be: %v, %q", h.m.marks, h.m.status)
	}
}

// TestAClosedMemberIsNotCountedStillMarked: a member closed since the
// last refresh is unmarked; the status doesn't call it still marked.
func TestAClosedMemberIsNotCountedStillMarked(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	h.gh.Mutate(func() { h.gh.PRs[model.Ident{Repo: infra, Number: 103}].State = "CLOSED" })
	h.m.tp.Confirm = func(string) bool { return true }
	h.key('A')
	if len(h.m.marks) != 0 || !strings.Contains(h.m.status, "approved 1 as alice: #101") || strings.Contains(h.m.status, "still marked") {
		t.Errorf("#103 unmarked and not counted as marked: %v, %q", h.m.marks, h.m.status)
	}
}
