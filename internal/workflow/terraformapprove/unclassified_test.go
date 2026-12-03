package terraformapprove

import (
	"strings"
	"testing"
)

// unclassifiedLine is the plan bot's line when it could not classify a
// plan: unbolded, so no verdict.
const unclassifiedLine = "Window (routing live): classification unavailable for this plan; the dispatcher treats it as disruptive and not revertible."

// TestUnclassifiedPlan: a digest whose window classification failed is
// not "Applies at once": with no window of dillodash's own, the confirm
// says the dispatcher classifies it again, and that its fail-safe is an
// attended night.
func TestUnclassifiedPlan(t *testing.T) {
	cfg := testCfg()
	cfg.MaintenanceWindow = nil
	pr := noWindowPR(unclassifiedLine)
	v, ok := PlanVerdicts(pr, "")[idA]
	check(t, "read as unclassified", ok && v.Unclassified && v.Verdict == UnclassifiedVerdict)
	check(t, "not disruptive: no queue question", !IsDisruptive(v))
	app, _ := approve(t, cfg, pr, script{confirms: []bool{true}})
	check(t, "no menu", len(app.Menus) == 0)
	q := ""
	if len(app.Questions) == 1 {
		q = app.Questions[0]
	}
	check(t, "never 'Applies at once'", !strings.Contains(q, "Applies at once"))
	check(t, "the confirm says what happens: "+q,
		strings.Contains(q, "classification unavailable — the dispatcher classifies again (fail-safe: an attended night)"))
	check(t, "a plain approve is posted", eq(posted(app), one(3622, "/approve "+idA)))
}
