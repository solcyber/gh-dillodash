package terraformapprove

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

// TestSetQueueWordNeverHidesANewerOutcome: the conductor's queue comment
// on a plan-set names the set id, so its words attach to the set. A
// member's failure after them is newer news: the card must read it, and
// A must not post again over a paged failure.
func TestSetQueueWordNeverHidesANewerOutcome(t *testing.T) {
	cfg := windowCfg()
	q := strings.ReplaceAll(queuedC, idA, setID)
	cs := append(append([]model.Comment{}, twoStacks()...), approveC(setID, "2026-10-22T19:00:00Z"),
		commentBy("window-bot", q, "2026-10-22T19:30:00Z"),
		commentBy("window-bot", scheduledC, "2026-10-22T21:00:00Z"),
		commentAt("## Window apply VERIFIED — `staging/15-canary` (member 1 of 2)\n\nPlan-id: `"+idA+"`", "2026-10-23T03:10:00Z"),
		commentAt("## Window apply FAILED verification — NOT reverted, human paged — `prod/07-warehouse` (member 2 of 2)\n\nPlan-id: `"+idB+"`\nApproved: `"+setID+"`", "2026-10-23T03:20:00Z"))
	pr := makePR(cs, headSHA)
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
	s := setOf(w.candidates(pr))
	check(t, "the set reads the member's failure: "+PlanStateLabel(s, false, cfg.TerraformApprove),
		strings.Contains(s.Outcome, "NOT reverted") && s.Retry == RetryPaged)
	app := wftest.New(cfg, "alice")
	app.DetailItm = pr
	app.Picks = []int{0, 0}
	app.Confirms = []bool{true}
	w.Approve(app, pr, nil)
	check(t, "A posts nothing over a paged failure", len(posted(app)) == 0 && hasLog(app, "notice:", "re-run nothing"))

	// a queue word newer than the member's outcome still wins
	cs = append(cs[:len(cs)-1:len(cs)-1], commentAt("## Apply FAILURE — `prod/07-warehouse` (member 2 of 2)\n\nPlan-id: `"+idB+"`", "2026-10-22T20:00:00Z"),
		commentBy("window-bot", scheduledC, "2026-10-22T21:30:00Z"))
	s = setOf(w.candidates(makePR(cs, headSHA)))
	check(t, "an older member failure, then the conductor: its word stands", s.Queue == "scheduled for tonight's window" && s.Outcome == "")
}
