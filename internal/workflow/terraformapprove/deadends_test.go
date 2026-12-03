package terraformapprove

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestRailsDestroyMismatchAndBehindMain: a rails refusal because the
// plan binary destroys another count than its digest said is one no
// approve fixes; a refusal because the approved head is behind main is
// refused the same way until the branch is updated and re-planned. A
// posts neither again.
func TestRailsDestroyMismatchAndBehindMain(t *testing.T) {
	cfg := testCfg()
	mismatchBold := "**Apply refused: the policy rails on `main` deny this plan (`prod/09-x`).** " +
		"the plan binary destroys 2 resource(s); its digest said 0; 0 failure(s), 0 warning(s); the binary destroys 2, its digest said 0.\n\n" +
		"```\nDENY: the plan binary destroys 2 resource(s); its digest said 0\n```\n\nNothing was applied."
	mismatchReport := railsReport("Policy rails from main (live): DENY. the plan binary destroys 2 resource(s); its digest said 0; 0 failure(s).")
	behind := "**Apply refused — `prod/09-x` at the approved head is behind `main`**. Since this PR branched, `main` changed these files, " +
		"and the approved head `1234567890ab` does not have them as `main` does:\n\n- terraform/live/prod/09-x/main.tf"
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
	for _, tc := range []struct {
		name, body, retry, next, offer string
	}{
		{"mismatch, bold", mismatchBold, RetryNever, "open an issue", "/approve: don't approve again"},
		{"mismatch, report", mismatchReport, RetryNever, "open an issue", "/approve: don't approve again"},
		{"behind main", behind, RetryReplan, "update the branch from main", "/approve: re-plan first"},
	} {
		pr := afterApprove(comment(tc.body))
		c := ExtractPlanCandidates(pr, cfg.TerraformApprove)[0]
		check(t, tc.name+": retry "+c.Retry, c.Retry == tc.retry && strings.Contains(c.Next, tc.next))
		app, _ := approve(t, cfg, pr, script{confirms: []bool{true}})
		check(t, tc.name+": nothing posted", len(posted(app)) == 0 && hasLog(app, "notice:", tc.next))
		label, _ := w.ApproveOffer(workflow.Focus{View: "detail", Detail: pr, Me: "alice"})
		check(t, tc.name+": offer "+label, label == tc.offer)
	}
	// a plain deny still says what to do when main gained a rule
	c := ExtractPlanCandidates(afterApprove(comment(railsDenyBold)), cfg.TerraformApprove)[0]
	check(t, "deny: change the stack when main gained a rule", strings.Contains(c.Next, "change the stack"))
}
