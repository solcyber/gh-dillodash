package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/widgets"
)

// TestARetargetWhileTheConfirmIsUpIsNotPosted: the base is read again
// after y; a member retargeted meanwhile is left out and stays marked.
func TestARetargetWhileTheConfirmIsUpIsNotPosted(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	h.key('A')
	if _, ok := h.m.modal.(*widgets.Confirm); !ok {
		t.Fatalf("no confirm: %q", h.m.status)
	}
	h.gh.Mutate(func() { h.gh.PRs[model.Ident{Repo: infra, Number: 103}].BaseRefName = "release/2026-12" })
	h.key('y')
	if calls := h.gh.CallsFor("approve"); len(calls) != 1 || calls[0].Number != 101 {
		t.Fatalf("only #101 is approved: %+v", calls)
	}
	if !strings.Contains(h.m.status, "#103 not posted: retargeted from main to release/2026-12") {
		t.Errorf("the status says why #103 wasn't posted: %q", h.m.status)
	}
	if got := markedNumbers(h); !got[103] || len(got) != 1 {
		t.Errorf("#103 keeps its mark: %v", got)
	}
}
