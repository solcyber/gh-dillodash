package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestARetargetedMarkIsLeftOut: the same head against another base is
// another diff; the set never approves it against the new base.
func TestARetargetedMarkIsLeftOut(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	h.gh.Mutate(func() { h.gh.PRs[model.Ident{Repo: infra, Number: 103}].BaseRefName = "release/2026-12" })
	var asked string
	h.m.tp.Confirm = func(q string) bool { asked = q; return true }
	h.key('A')
	if !strings.Contains(asked, "left out: #103 (retargeted from main to release/2026-12 since you marked it") {
		t.Fatalf("the confirm says #103 is out and why: %q", asked)
	}
	if calls := h.gh.CallsFor("approve"); len(calls) != 1 || calls[0].Number != 101 {
		t.Errorf("only #101 is approved: %+v", calls)
	}
	if got := markedNumbers(h); !got[103] || len(got) != 1 {
		t.Errorf("#103 keeps its mark: %v", got)
	}
}

// TestAMarkRefusesARetargetSinceYouOpenedIt: m takes only the diff the
// viewer read, head and base.
func TestAMarkRefusesARetargetSinceYouOpenedIt(t *testing.T) {
	h := setWorld(t)
	h.selectPR(101)
	h.named("enter")
	h.key('q')
	h.setOn101(func(p *model.PR) { p.BaseRefName, p.UpdatedAt = "release/2026-12", t0.Add(time.Minute) }) // a retarget updates the PR
	h.refreshNow()
	h.selectPR(101)
	h.key('m')
	if len(h.m.marks) != 0 || !strings.Contains(h.m.status, "the list shows it against release/2026-12, you opened it against main") {
		t.Fatalf("the retargeted head isn't taken unread: %v, %q", h.m.marks, h.m.status)
	}
	h.mark(101)
	if len(h.m.marks) != 1 {
		t.Errorf("opened against the new base, m takes it: %v (%q)", h.m.marks, h.m.status)
	}
}
