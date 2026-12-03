package releasepr

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestNowOnYourApprovalReReadsTheHead: A on a release you approved earlier
// posts the release-now command alone, which releases whatever the head
// is when the lane reads it. A head that moved since you read it, or one
// that can't be read again, posts nothing.
func TestNowOnYourApprovalReReadsTheHead(t *testing.T) {
	patchNow(t, utc(14, 0))
	w, app := newWF(t, true)
	pr := approved(makeRelease(relOpts{}), "alice")
	app.Fake.AnyHead = "pushedafter"
	app.Picks, app.Prompts, app.Confirms = []int{0}, []string{reason}, []bool{true}
	w.Approve(app, pr, nil)
	if len(app.Fake.CommentsPosted) != 0 || len(app.Fake.Dispatches) != 0 {
		t.Fatalf("a moved head posts nothing: %v %v", app.Fake.CommentsPosted, app.Fake.Dispatches)
	}
	if !logHas(app, "notice", "moved from relsha to pusheda") {
		t.Errorf("says the head moved: %q", app.Log)
	}

	w, app = newWF(t, true)
	pr = approved(makeRelease(relOpts{}), "alice")
	app.Fake.AnyHead = ""
	app.Fake.Fail = map[string]error{"pr_head": &ghapi.Error{Status: 502, Message: "GitHub 502 Bad Gateway"}}
	app.Picks, app.Prompts, app.Confirms = []int{0}, []string{reason}, []bool{true}
	w.Approve(app, pr, nil)
	if len(app.Fake.CommentsPosted) != 0 {
		t.Fatalf("an unread head posts nothing: %v", app.Fake.CommentsPosted)
	}
	if !logHas(app, "notice", "couldn't re-read") {
		t.Errorf("says the head could not be read: %q", app.Log)
	}
}

// TestSetNowReReadsApprovedHeads: the whole-set NOW posts a command on
// members you approved earlier too; one of those moving stops the set
// before anything is posted.
func TestSetNowReReadsApprovedHeads(t *testing.T) {
	patchNow(t, outWindow)
	w, app, rels := setWorld(t)
	for _, r := range rels {
		approved(r, "alice")
	}
	app.Fake.HeadReads[rels[2].Ident()] = "0ther0ther"
	app.Picks, app.Prompts, app.Confirms = []int{0}, []string{reason}, []bool{true}
	w.Approve(app, rels[2], rels[2])
	if len(app.Fake.CommentsPosted) != 0 || len(app.Fake.Dispatches) != 0 || len(app.Fake.Approvals) != 0 {
		t.Fatalf("nothing posted: %v %v %v", app.Fake.CommentsPosted, app.Fake.Dispatches, app.Fake.Approvals)
	}
	if !logHas(app, "notice", "moved from") {
		t.Errorf("names the moved head: %q", app.Log)
	}
}

// TestRefireMayHaveLanded: a refire that times out may have reached the
// manifest repo: the release may be starting, so the status line never
// sends the viewer to merge by hand.
func TestRefireMayHaveLanded(t *testing.T) {
	patchNow(t, utc(14, 0))
	w, app := newWF(t, true)
	pr := makeRelease(relOpts{})
	app.Confirms = []bool{true}
	app.Fake.Fail = map[string]error{"dispatch": &ghapi.Error{Message: "network error: context deadline exceeded"}}
	w.refire(app, pr, "web-portal#42", 77)
	last := app.Last()
	if strings.Contains(last, "merge by hand") || !strings.Contains(last, "may have failed") {
		t.Errorf("status: %q", last)
	}
}

// TestSetNowStopsOnAMergedMember: a member merged meanwhile (its head
// unchanged) stops the set: the command would name a release that can
// no longer go, and the lane would wait for it.
func TestSetNowStopsOnAMergedMember(t *testing.T) {
	patchNow(t, outWindow)
	w, app, rels := setWorld(t)
	for _, r := range rels {
		approved(r, "alice")
	}
	gone := *rels[1]
	gone.State = "MERGED"
	app.Fake.PRs = map[model.Ident]*model.PR{rels[1].Ident(): &gone}
	app.Picks, app.Prompts, app.Confirms = []int{0}, []string{reason}, []bool{true}
	w.Approve(app, rels[0], rels[0])
	if len(app.Fake.CommentsPosted) != 0 {
		t.Fatalf("nothing posted: %v", app.Fake.CommentsPosted)
	}
	if !logHas(app, "notice", "is merged now") {
		t.Errorf("says the member merged: %q", app.Log)
	}
}
