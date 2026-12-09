package terraformapprove

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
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
	app.Fake.AnyHead = pr.HeadRefOid // the head re-read before the command: unmoved
	app.Fake.Fail["approve"] = &ghapi.Error{Status: 502, Message: "GitHub 502 Bad Gateway"}
	w.Approve(app, pr, nil)
	if len(app.Fake.CommentsPosted) != 1 || len(app.Fake.Approvals) != 0 {
		t.Fatalf("the command posted, the review failed: %v %v", app.Fake.CommentsPosted, app.Fake.Approvals)
	}
	if !hasLog(app, "ok:", "A offers it again") {
		t.Errorf("says A retries the review: %q", app.Log)
	}

	delete(app.Fake.Fail, "approve")
	app.Picks = []int{0}
	w.Approve(app, pr, nil)
	if len(app.Fake.CommentsPosted) != 1 {
		t.Errorf("no second /approve: %v", app.Fake.CommentsPosted)
	}
	if len(app.Fake.Approvals) != 1 {
		t.Errorf("the review went in: %v", app.Fake.Approvals)
	}
	if m := app.Menus[len(app.Menus)-1]; !strings.Contains(m[0], "review approval failed") || !strings.Contains(m[1], "no second") || !strings.HasPrefix(m[2], "go on") {
		t.Errorf("the menu says what is owed and keeps the plans: %q", m)
	}
	if w.owesReview(pr, "alice") {
		t.Error("nothing owed after the review went in")
	}
}

// TestReviewOwedOnlyAfterAPassingFailure: a review GitHub refuses for
// good (a 422) records nothing owed, and a review GitHub shows as yours
// clears the debt.
func TestReviewOwedOnlyAfterAPassingFailure(t *testing.T) {
	cfg := testCfg()
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
	app := wftest.New(cfg, "alice")
	pr := simple("s/x", idA, 0)
	app.DetailItm, app.Confirms = pr, []bool{true}
	app.Fake.AnyHead = pr.HeadRefOid // the head re-read before the command: unmoved
	app.Fake.Fail["approve"] = &ghapi.Error{Status: 422, Message: "Unprocessable"}
	w.Approve(app, pr, nil)
	if w.owesReview(pr, "alice") {
		t.Error("a 422 is not owed")
	}
	w.noteReviewOwed(pr)
	pr.Opinions.Nodes = []model.Review{{Author: model.Actor{Login: "alice"}, State: "APPROVED", Commit: &model.ReviewCommit{Oid: pr.HeadRefOid}}}
	if w.owesReview(pr, "alice") {
		t.Error("an approval GitHub shows clears the debt")
	}
}
