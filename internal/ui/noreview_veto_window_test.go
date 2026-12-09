package ui

import (
	"context"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestAVetoHoldsWhileTheNextRefreshReads: a PR GitHub blocks stays a
// review owed while the next refresh's no-review read is done and its
// veto not yet run. The screen answers from the cache all along, so a
// verdict published before the veto shows "no review needed" for that
// part of every refresh.
func TestAVetoHoldsWhileTheNextRefreshReads(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.gh.Mutate(func() { h.gh.Rules["acme/infra@main"] = model.BranchRules{Known: true, CodeOwner: true} })
	h.setOn101(func(p *model.PR) { p.MergeStateStatus = "BLOCKED" })
	h.load()
	r, ok := h.rowOf(101)
	if !ok {
		t.Fatal("#101 is not listed")
	}
	pr := r.Item.(*model.PR)
	if label, _, _, _ := h.m.decision(pr, nil); label == model.LabelNoReview {
		t.Fatalf("vetoed after the first load: %q", label)
	}
	// the next refresh's read lands; its veto has not run yet
	h.m.noReview.read(context.Background(), h.gh, h.m.allPRs, h.m.repos)
	if label, _, _, _ := h.m.decision(pr, nil); label == model.LabelNoReview {
		t.Errorf("a PR GitHub blocks reads %q between the read and the veto", label)
	}
	if h.m.noReview.is(pr) {
		t.Error("is answers from a verdict the veto has not seen")
	}
}

// TestAnUnblockedPRIsNoReviewOnceItsRefreshLands: the verdict a read
// holds back is published by the veto, so a PR GitHub stops blocking
// moves on the refresh that sees it.
func TestAnUnblockedPRIsNoReviewOnceItsRefreshLands(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.gh.Mutate(func() { h.gh.Rules["acme/infra@main"] = model.BranchRules{Known: true, CodeOwner: true} })
	h.setOn101(func(p *model.PR) { p.MergeStateStatus = "BLOCKED" })
	h.load()
	if got := h.sectionOf(101); got == "no review needed (1)" {
		t.Fatalf("blocked: %q", got)
	}
	h.setOn101(func(p *model.PR) { p.MergeStateStatus = "CLEAN" })
	h.refreshNow()
	if got := h.sectionOf(101); got != "no review needed (1)" {
		t.Errorf("unblocked: %q", got)
	}
}
