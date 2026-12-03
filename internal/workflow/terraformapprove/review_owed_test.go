package terraformapprove

import (
	"errors"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

// TestReviewOwedAfterAFailedReview: the /approve posted, then its review
// approval failed. The row reads approved (the command is the operative
// approval), but the merge still needs the review: the next A offers the
// review alone and never posts the command a second time.
func TestReviewOwedAfterAFailedReview(t *testing.T) {
	cfg := testCfg()
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
	app := wftest.New(cfg, "alice")
	pr := simple("s/x", idA, 0)
	app.DetailItm, app.Confirms = pr, []bool{true}
	app.Fake.Fail["approve"] = errors.New("POST -> 500: boom")
	w.Approve(app, pr, nil)
	if len(app.Fake.CommentsPosted) != 1 || len(app.Fake.Approvals) != 0 {
		t.Fatalf("the command posted, the review failed: %v %v", app.Fake.CommentsPosted, app.Fake.Approvals)
	}
	if !hasLog(app, "ok:", "A submits it again") {
		t.Errorf("says A retries the review: %q", app.Log)
	}

	delete(app.Fake.Fail, "approve")
	app.Confirms = []bool{true}
	w.Approve(app, pr, nil)
	if len(app.Fake.CommentsPosted) != 1 {
		t.Errorf("no second /approve: %v", app.Fake.CommentsPosted)
	}
	if len(app.Fake.Approvals) != 1 {
		t.Errorf("the review went in: %v", app.Fake.Approvals)
	}
	if q := app.Questions[len(app.Questions)-1]; !strings.Contains(q, "review approval failed") || !strings.Contains(q, "no second") {
		t.Errorf("the question says what is owed: %q", q)
	}

	// paid: A is back to the ordinary path
	app.Confirms = []bool{true}
	if w.owesReview(pr) {
		t.Error("nothing owed after the review went in")
	}
}
