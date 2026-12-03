package terraformapprove

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestUnclassifiedUnderAWindow: with a window, an unclassified plan is
// read the dispatcher's fail-safe way, disruptive and not revertible: A
// asks queue or now, and now takes the outside-window flag.
func TestUnclassifiedUnderAWindow(t *testing.T) {
	cfg := testCfg()
	app, _ := approve(t, cfg, noWindowPR(unclassifiedLine), script{picks: []int{1}, prompts: []string{reason}, confirms: []bool{true}})
	check(t, "the queue-or-now question is asked", len(app.Menus) == 1 && strings.Contains(app.Menus[0][2], "--outside-window") && strings.Contains(app.Menus[0][0], "not revertible"))
	check(t, "now posts the flag", eq(posted(app), one(3622, `/approve `+idA+` --outside-window="`+reason+`"`)))
	app, _ = approve(t, cfg, noWindowPR(unclassifiedLine), script{picks: []int{0}, confirms: []bool{true}})
	q := ""
	if len(app.Questions) == 1 {
		q = app.Questions[0]
	}
	check(t, "queued: the confirm says it queues, never at once: "+q, strings.Contains(q, "queues the apply") && !strings.Contains(q, "Applies at once"))
}

// TestUnclassifiedMemberOfASet: a set whose members are non-disruptive
// and unclassified takes the unclassified reading, not "applies at once".
func TestUnclassifiedMemberOfASet(t *testing.T) {
	cs := []model.Comment{
		comment(digest("staging/15-canary", idA, 0, 200, "non-disruptive")),
		comment(digest("prod/07-warehouse", idB, 0, 200, "") + unclassifiedLine + "\n"),
		comment(planSet(headSHA, member{"staging/15-canary", idA, 0}, member{"prod/07-warehouse", idB, 0})),
	}
	v := PlanVerdicts(makePR(cs, headSHA), "")[setID]
	check(t, "the set reads unclassified: "+v.Verdict, v.Unclassified)
}
