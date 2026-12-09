package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestASetReadsNoDetailAfterY: after y each member is checked with the
// light head read just before its post, not a whole detail read.
func TestASetReadsNoDetailAfterY(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103, 104)
	var atY int
	h.m.tp.Confirm = func(string) bool { atY = h.gh.Reads["pr_detail"]; return true }
	h.key('A')
	if n := len(h.gh.CallsFor("approve")); n != 3 {
		t.Fatalf("all three approved: %d (%q)", n, h.m.errText)
	}
	if got := h.gh.Reads["pr_detail"]; got != atY {
		t.Errorf("detail reads after y: %d, want none", got-atY)
	}
}

// TestACommandMemberWhoseBaseCantBeReadIsNotPosted: an unpinned command
// goes only on a base read again after y; a review, pinned to its head,
// may go without one.
func TestACommandMemberWhoseBaseCantBeReadIsNotPosted(t *testing.T) {
	h := tfSetWorld(t, 0)
	h.mark(101, 103)
	h.m.tp.Confirm = func(string) bool {
		h.gh.Mutate(func() {
			for _, n := range []int{101, 103} {
				h.gh.PRs[model.Ident{Repo: infra, Number: n}].BaseRefName = "" // the read brings no base
			}
		})
		return true
	}
	h.key('A')
	if calls := h.gh.CallsFor("approve"); len(calls) != 1 || calls[0].Number != 101 {
		t.Errorf("#101's review goes: %+v", calls)
	}
	if n := len(h.gh.CallsFor("comment")); n != 0 {
		t.Errorf("no /approve on #103: %d posted", n)
	}
	if !strings.Contains(h.m.errText, "#103 not posted: its base couldn't be read again") {
		t.Errorf("the stop says why: %q", h.m.errText)
	}
}
