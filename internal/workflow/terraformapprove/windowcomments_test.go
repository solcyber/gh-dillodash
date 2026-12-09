package terraformapprove

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

// The window conductor's comments on a queued PR, in its own words.
var (
	queuedC = "**Queued for the maintenance window: the night of 2026-10-22, 23:00 ET** (`2026-10-23T03:00:00Z`). Manifest: #12.\n\n" +
		"Window (routing live): **disruptive · revertible**\n\nAuto-revert applies if verification fails.\n\n" +
		"To apply now instead, post `/approve " + idA + " --outside-window=\"<reason>\"` (a reason of 20+ characters; it is recorded). " +
		"A push to this PR drops it from the queue: the approval is re-validated at 21:00 and again at the apply.\n\n" +
		`<!-- window-queue {"comment_id": 1, "plan_id": "` + idA + `", "night": "2026-10-22", "revertible": true, "disruptive": true} -->`
	scheduledC    = "**Scheduled** for the maintenance window tonight (2026-10-22): lane `a`, start `2026-10-23T03:00:00Z`. Manifest: #12."
	notScheduledC = "**Not scheduled tonight (2026-10-22): attended-only** — not revertible, and nobody posted /attend; second reason. " +
		"It stays queued for the next night. Manifest: #12."
	rolledC     = "**Rolled:** it needs an attendee (not revertible), and no attendee posted `/release` on the manifest. It stays queued."
	rolledVoidC = "**Rolled:** at its slot the approval no longer validated — the PR's head moved since the freeze (re-cut)."
	removedC    = "**Removed from the maintenance window** by @bob (`/window-cancel` on acme/infra#12). Approve again to re-queue it."
)

// windowCfg is the fixture config with the conductor on its own login.
func windowCfg() *config.Config {
	cfg := testCfg()
	cfg.MaintenanceWindow.ConductorBot = "window-bot"
	return cfg
}

func queuedPR(bodies ...string) *model.PR {
	cs := []model.Comment{comment(digest("prod/09-x", idA, 0, 200, "disruptive · revertible")), approveC(idA, "2026-10-22T19:00:00Z")}
	for _, b := range bodies {
		cs = append(cs, commentBy("window-bot", b, "2026-10-22T19:30:00Z"))
	}
	return makePR(cs, headSHA)
}

func windowCand(cfg *config.Config, pr *model.PR) Candidate {
	return New(cfg.TerraformApprove, cfg.MaintenanceWindow).candidates(pr)[0]
}

// TestWindowConductorComments: the card follows the conductor past
// "/approve posted": queued (for which night), scheduled, not scheduled
// tonight, rolled, removed; removed and a rolled re-validation mean the
// approve no longer stands.
func TestWindowConductorComments(t *testing.T) {
	cfg := windowCfg()
	ta := cfg.TerraformApprove
	for _, tc := range []struct {
		body, label string
		void        bool
	}{
		{queuedC, "queued for the window, night of 2026-10-22", false},
		{scheduledC, "scheduled for tonight's window", false},
		{notScheduledC, "not scheduled tonight: attended-only (not revertible, and nobody posted /attend)", false},
		{rolledC, "rolled: it needs an attendee", false},
		{rolledVoidC, "rolled: at its slot the approval no longer validated", true},
		{removedC, "removed from the window by @bob", true},
	} {
		c := windowCand(cfg, queuedPR(tc.body))
		check(t, "queue label: "+c.Queue, c.Queue == tc.label && c.QueueVoid == tc.void && c.Outcome == "")
		lbl := PlanStateLabel(c, false, ta)
		check(t, "card label: "+lbl, strings.HasPrefix(lbl, tc.label) && strings.Contains(lbl, "re-queue") == tc.void)
	}
	// the newest word wins, and the conductor's are read in order
	c := windowCand(cfg, queuedPR(queuedC, scheduledC))
	check(t, "queued then scheduled: scheduled", c.Queue == "scheduled for tonight's window")
	// an apply outcome after it is newer news
	pr := queuedPR(queuedC, scheduledC)
	pr.Comments.Nodes = append(pr.Comments.Nodes, outcome("Apply FAILURE — `prod/09-x` (member 1 of 1)", idA, "Plan-id"))
	c = windowCand(cfg, pr)
	check(t, "a later FAILURE replaces the window state", c.Queue == "" && strings.Contains(c.Outcome, "FAILED"))
	// a fresh approve after a removal clears it
	pr = queuedPR(removedC)
	pr.Comments.Nodes = append(pr.Comments.Nodes, approveC(idA, "2026-10-22T20:00:00Z"))
	check(t, "a fresh approve clears the removal", PlanStateLabel(windowCand(cfg, pr), false, ta) == "/approve posted")
	// only the bots' words count
	pr = queuedPR()
	pr.Comments.Nodes = append(pr.Comments.Nodes, commentBy("mallory", removedC, "2026-10-22T19:30:00Z"))
	check(t, "a person's copy is not the conductor's", windowCand(cfg, pr).Queue == "")
	// the digest bot's own conductor comments count when the logins match
	pr = queuedPR()
	pr.Comments.Nodes = append(pr.Comments.Nodes, comment(scheduledC))
	check(t, "the digest bot posting for the conductor", ExtractPlanCandidates(pr, ta)[0].Queue == "scheduled for tonight's window")
}

// TestWindowStateOnApprove: A after a removal says the earlier approve
// is gone and approves again; a still-queued plan says the window
// applies it.
func TestWindowStateOnApprove(t *testing.T) {
	cfg := windowCfg()
	app := wftest.New(cfg, "alice")
	app.DetailItm = queuedPR(removedC)
	app.Fake.AnyHead = app.DetailItm.(*model.PR).HeadRefOid // the head re-read before the command: unmoved
	app.Picks = []int{0}
	app.Confirms = []bool{true}
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
	w.Approve(app, app.DetailItm.(*model.PR), nil)
	check(t, "removed: the confirm says the earlier approve no longer stands",
		len(app.Questions) == 1 && strings.Contains(app.Questions[0], "no longer stands"))
	check(t, "removed: it posts again", len(posted(app)) == 1)
	label, _ := w.ApproveOffer(workflow.Focus{View: "detail", Detail: queuedPR(removedC), Me: "alice"})
	check(t, "removed: A offers the approve", label == "/approve plan")

	app = wftest.New(cfg, "alice")
	app.DetailItm = queuedPR(scheduledC)
	app.Fake.AnyHead = app.DetailItm.(*model.PR).HeadRefOid // the head re-read before the command: unmoved
	app.Picks = []int{0}
	app.Confirms = []bool{false}
	w.Approve(app, app.DetailItm.(*model.PR), nil)
	check(t, "scheduled: the confirm says the window applies it",
		len(app.Questions) == 1 && strings.Contains(app.Questions[0], "the window applies it"))
}
