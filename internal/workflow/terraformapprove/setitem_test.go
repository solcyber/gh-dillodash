package terraformapprove

import (
	"errors"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/clock/clocktest"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

func setItem(t *testing.T, pr *model.PR) (workflow.SetItem, bool, string) {
	t.Helper()
	cfg := testCfg()
	app := wftest.New(cfg, "alice")
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
	return w.SetItem(app, pr, nil)
}

// TestSetPostsWhatAPosts: a set member's command is byte for byte what A
// posts on the same plan when it asks nothing.
func TestSetPostsWhatAPosts(t *testing.T) {
	app, _ := approve(t, testCfg(), simple("prod/07-warehouse", idA, 0), script{confirms: []bool{true}})
	item, mine, why := setItem(t, simple("prod/07-warehouse", idA, 0))
	if !mine || why != "" {
		t.Fatalf("a plain plan joins a set: mine=%v why=%q", mine, why)
	}
	if got := posted(app); len(got) != 1 || got[0] != "3622:"+item.Command {
		t.Errorf("A posted %q, the set would post %q", got, item.Command)
	}
	if item.What != "/approve" || !strings.HasPrefix(item.Note, "applies at once") {
		t.Errorf("item %+v", item)
	}
	if len(app.Questions) != 1 {
		t.Errorf("the single path asked more than its confirm: %q", app.Questions)
	}
}

func TestSetLeavesOutWhatNeedsAQuestion(t *testing.T) {
	for name, tc := range map[string]struct {
		pr   *model.PR
		want string
	}{
		"destroys":                 {simple("prod/07-warehouse", idA, 2), "it destroys 2 — approve it alone"},
		"an unknown destroy count": {noSummary("prod/07-warehouse", idA), "destroy count can't be read"},
		"two live plans": {makePR([]model.Comment{
			comment(digest("prod/07-warehouse", idA, 0, 100, "")),
			comment(digest("prod/08-other", idB, 0, 100, "")),
		}, "sha1"), "2 live plans"},
		"already posted": {makePR([]model.Comment{
			comment(digest("prod/07-warehouse", idA, 0, 100, "")),
			approveC(idA, "2026-10-22T18:20:00Z"),
		}, "sha1"), "already posted"},
	} {
		item, mine, why := setItem(t, tc.pr)
		if !mine || !strings.Contains(why, tc.want) || item.Command != "" {
			t.Errorf("%s: mine=%v why=%q item=%+v; want why containing %q and no command", name, mine, why, item, tc.want)
		}
	}
}

func TestSetCeremonies(t *testing.T) {
	cer := makePR([]model.Comment{comment(ceremony(headSHA, "disruptive"))}, headSHA)
	clocktest.Freeze(t, at("2026-10-22T19:00:00Z")) // 15:00 ET: outside its window
	if item, mine, why := setItem(t, cer); !mine || item.Command != "" || !strings.Contains(why, "a disruptive ceremony outside 23:00-23:28") {
		t.Errorf("outside its window it is left out: %+v %v %q", item, mine, why)
	}
	clocktest.Freeze(t, at("2026-10-23T03:10:00Z")) // 23:10 ET: inside
	if item, _, why := setItem(t, cer); item.Command != "/approve "+cid || why != "" || !strings.Contains(item.Note, "runs now") {
		t.Errorf("inside its window it is a plain approve that runs now: %+v %q", item, why)
	}
	plain := makePR([]model.Comment{comment(ceremony(headSHA, ""))}, headSHA)
	if item, _, why := setItem(t, plain); item.Command != "/approve "+cid || why != "" {
		t.Errorf("a non-disruptive ceremony is a plain approve: %+v %q", item, why)
	}
}

func TestSetQueuesADisruptivePlan(t *testing.T) {
	item, mine, why := setItem(t, windowed("disruptive · revertible", 0, false))
	if !mine || why != "" || item.Command != "/approve "+idA {
		t.Fatalf("a disruptive plan joins as a plain approve: %+v %v %q", item, mine, why)
	}
	if !strings.Contains(item.Note, "queues for") || !strings.Contains(item.Note, "23:00 ET window") {
		t.Errorf("the note says it queues: %q", item.Note)
	}
	item, _, _ = setItem(t, windowed("disruptive · NOT revertible", 0, false))
	if !strings.Contains(item.Note, "a night someone attends") {
		t.Errorf("not revertible says it needs an attended night: %q", item.Note)
	}
}

func TestANoPlanPRIsNotTheWorkflows(t *testing.T) {
	if _, mine, _ := setItem(t, makePR(nil, "sha1")); mine {
		t.Error("a PR with no digest gets a review alone from the core")
	}
}

// TestSetPostedRemembersAFailedReview: a review that failed in passing
// after the command is offered again by A, as after A's own.
func TestSetPostedRemembersAFailedReview(t *testing.T) {
	cfg := testCfg()
	app := wftest.New(cfg, "alice")
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
	pr := simple("prod/07-warehouse", idA, 0)
	w.SetPosted(app, pr, workflow.SetItem{}, errors.New("plain failure"))
	if w.owesReview(pr, "alice") {
		t.Error("a plain failure is not remembered")
	}
	w.SetPosted(app, pr, workflow.SetItem{}, &ghapi.Error{Message: "network error: reset"})
	if !w.owesReview(pr, "alice") {
		t.Error("an ambiguous failure is remembered")
	}
	if _, _, why := w.SetItem(app, pr, nil); !strings.Contains(why, "approve it alone") {
		t.Errorf("an owed review keeps it out of the next set: %q", why)
	}
}
