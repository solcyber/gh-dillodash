package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestAReviewRequestIsAReviewOwed: a PR someone asked a review of
// awaits that review, whatever CODEOWNERS says; it stays under pull
// requests and on the viewer's turn, in the list and the detail.
func TestAReviewRequestIsAReviewOwed(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.setOn101(func(p *model.PR) { p.ReviewRequests = &model.ReviewRequests{TotalCount: 1} })
	h.load()
	if got := h.sectionOf(101); !strings.HasPrefix(got, "pull requests") {
		t.Fatalf("#101 is under %q, want pull requests", got)
	}
	r, _ := h.rowOf(101)
	if turn := h.m.turnOf(r); turn.Kind != workflow.TurnYou {
		t.Errorf("a review asked for is the viewer's turn: %+v", turn)
	}
	if label, _, _, _ := h.m.decision(r.Item.(*model.PR), nil); label == model.LabelNoReview {
		t.Errorf("decision says %q", label)
	}
}

// TestAnsweredRequestFreesTheLane: once the request is answered (no
// request pending) the PR is a candidate again.
func TestAnsweredRequestFreesTheLane(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.setOn101(func(p *model.PR) { p.ReviewRequests = &model.ReviewRequests{TotalCount: 1} })
	h.load()
	h.setOn101(func(p *model.PR) { p.ReviewRequests = &model.ReviewRequests{} })
	h.refreshNow()
	if got := h.sectionOf(101); got != "no review needed (1)" {
		t.Errorf("no request pending: %q", got)
	}
}
