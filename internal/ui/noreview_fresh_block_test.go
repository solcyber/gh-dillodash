package ui

import (
	"context"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestAFreshCopyGitHubBlocksOwesAReview: the refresh found #101 needs
// no review; a detail read since finds GitHub blocking it (a CODEOWNERS
// change now owns its path). That copy owes a review, in the detail and
// in a set approve, though the refresh's verdict still stands.
func TestAFreshCopyGitHubBlocksOwesAReview(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.load()
	if got := h.sectionOf(101); got != "no review needed (1)" {
		t.Fatalf("the refresh puts #101 in the section first: %q", got)
	}
	h.setOn101(func(p *model.PR) { p.MergeStateStatus = "BLOCKED" })
	r, _ := h.rowOf(101)
	fresh, err := h.m.fetchPRDetail(context.Background(), infra, 101, r.Item.(*model.PR))
	if err != nil {
		t.Fatal(err)
	}
	if l, _, _, _ := h.m.decision(fresh, nil); l == model.LabelNoReview {
		t.Errorf("a fresh copy GitHub blocks reads %q", l)
	}
	if why := h.m.markRefusal(fresh); why == "it needs no review" {
		t.Errorf("a set approve would leave it out as needing none: %q", why)
	}
}

// TestUnreadReviewRequestsAreADoubt: a PR whose review requests weren't
// read (the field came back null) is not worked out.
func TestUnreadReviewRequestsAreADoubt(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.setOn101(func(p *model.PR) { p.ReviewRequests = nil })
	h.load()
	if got := h.sectionOf(101); got == "no review needed (1)" {
		t.Errorf("unread requests counted as none: #101 under %q", got)
	}
}
