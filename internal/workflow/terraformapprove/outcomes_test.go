package terraformapprove

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// The policy rails' words, as the apply workflow posts them: a bold
// refusal from the rails step, then the member's report.
const (
	railsDenyBold = "**Apply refused: the policy rails on `main` deny this plan (`prod/09-x`).** " +
		"Rail 1: the account is not on the allowlist.\n\n```\nDENY: aws_iam_role.x\n```\n\n" +
		"Nothing was applied. If this PR changes one of those inputs, merge that change in a PR of its own first, then re-plan this one."
	railsErrorBold = "**Apply refused: the policy rails on `main` could not be evaluated (`prod/09-x`).** " +
		"The rules tool's download failed.\n\nNothing was applied. An apply that cannot be checked does not run."
)

// railsReport is the member report headed "Apply REFUSED — the policy
// rails on main"; line is its verdict line ("" when the step failed
// before it reached one).
func railsReport(line string) string {
	return "## Apply REFUSED — the policy rails on main (nothing applied) — `prod/09-x` (member 1 of 1)\n\n" +
		"Stack: `prod/09-x`\nPlan-id: `" + idA + "`\nApproved: `" + idA + "`\nApprover: @carol\n" +
		"Run: https://github.com/acme/infra/actions/runs/300\n\n" + line + "\n"
}

func afterApprove(extra ...model.Comment) *model.PR {
	cs := []model.Comment{comment(digest("prod/09-x", idA, 0, 200, "")), approveC(idA, "2026-10-22T19:00:00Z")}
	return makePR(append(cs, extra...), headSHA)
}

// TestPolicyRailsRefusals: the rails' refusals read as refused, with the
// reason's first words, and say what to do next.
func TestPolicyRailsRefusals(t *testing.T) {
	cfg := testCfg().TerraformApprove
	for _, tc := range []struct {
		name  string
		body  string
		label string
		retry string
	}{
		{"bold deny", railsDenyBold, "refused: the policy rails deny this plan", RetryRead},
		{"bold not evaluated", railsErrorBold, "refused: the policy rails could not be evaluated", RetryResume},
		{"report, deny", railsReport("Policy rails from main (live): DENY. rail 1 denies the account."), "refused: the policy rails deny this plan", RetryRead},
		{"report, not evaluated", railsReport("Policy rails from main (live): NOT EVALUATED. the plan could not be read back."), "refused: the policy rails could not be evaluated", RetryResume},
		{"report, no verdict", railsReport(""), "refused: the policy rails could not be evaluated", RetryResume},
	} {
		c := ExtractPlanCandidates(afterApprove(comment(tc.body)), cfg)[0]
		check(t, tc.name+": label "+PlanStateLabel(c, false, cfg), PlanStateLabel(c, false, cfg) == tc.label)
		check(t, tc.name+": retry "+c.Retry, c.Retry == tc.retry)
		check(t, tc.name+": a next step", c.Next != "" && !strings.Contains(c.Next, "{cmd}"))
	}
	// the bold refusal, then the report: the report is the newer word
	c := ExtractPlanCandidates(afterApprove(comment(railsDenyBold),
		comment(railsReport("Policy rails from main (live): DENY. rail 1."))), cfg)[0]
	check(t, "bold then report: still a deny", c.Outcome == "refused: the policy rails deny this plan")
	check(t, "a rails refusal is never a digest", NotADigestRE.MatchString(railsDenyBold) && NotADigestRE.MatchString(railsReport("")))
	check(t, "a colon after 'Apply refused' is a refusal", ApplyRefusedRE.MatchString("**Apply refused: something else.**"))
	// the shadow-mode words refuse nothing
	c = ExtractPlanCandidates(afterApprove(comment("**The policy rails on `main` would refuse this apply (shadow, not enforced yet): `prod/09-x`.** x\n\nThe apply continues.")), cfg)[0]
	check(t, "shadow: still /approve posted", c.Outcome == "" && PlanStateLabel(c, false, cfg) == "/approve posted")
}

// TestNextSteps: the confirm says what the last outcome asks for, and
// only a transient one says re-posting resumes it; a stale, reverted or
// paged plan is not posted again.
func TestNextSteps(t *testing.T) {
	cfg := testCfg()
	confirmOf := func(pr *model.PR) (string, []string) {
		app, _ := approve(t, cfg, pr, script{confirms: []bool{true}})
		q := ""
		if len(app.Questions) > 0 {
			q = app.Questions[0]
		}
		return q, posted(app)
	}
	q, _ := confirmOf(afterApprove(outcome("Apply FAILURE — `prod/09-x` (member 1 of 1)", idA, "Plan-id")))
	check(t, "FAILURE: re-posting resumes it", strings.Contains(q, "Next: re-posting the same /approve resumes it."))
	q, _ = confirmOf(afterApprove(comment(railsErrorBold)))
	check(t, "rails not evaluated: transient, a retry", strings.Contains(q, "retries it"))
	q, out := confirmOf(afterApprove(comment(railsDenyBold)))
	check(t, "rails deny: re-plan advice, no 'resumes it'", strings.Contains(q, "PR of its own") && !strings.Contains(q, "resumes it"))
	check(t, "rails deny: still postable (the PR body may have been the cause)", len(out) == 1)

	for _, tc := range []struct{ name, heading, want string }{
		{"stale", "Apply REFUSED — saved plan is stale (nothing applied) — `prod/09-x` (member 1 of 1)", "re-run the plan workflow"},
		{"auto-reverted", "Window apply FAILED verification — AUTO-REVERTED (the PR stays unmerged) — `prod/09-x` (member 1 of 1)", "never /approve the reverted plan"},
		{"not reverted", "Window apply FAILED verification — NOT reverted, human paged — `prod/09-x`", "re-run nothing"},
	} {
		pr := afterApprove(outcome(tc.heading, idA, "Plan-id"))
		app, handled := approve(t, cfg, pr, script{confirms: []bool{true, true}})
		check(t, tc.name+": handled", handled)
		check(t, tc.name+": nothing posted", len(posted(app)) == 0 && len(app.Questions) == 0)
		check(t, tc.name+": the notice names the next step", hasLog(app, "notice:", tc.want))
		w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
		label, ok := w.ApproveOffer(workflow.Focus{View: "detail", Detail: pr, Me: "alice"})
		check(t, tc.name+": A does not offer a re-post that would work: "+label, ok && strings.Contains(label, ": "))
	}
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
	label, _ := w.ApproveOffer(workflow.Focus{View: "detail", Detail: afterApprove(outcome("Apply FAILURE — `x`", idA, "Plan-id")), Me: "alice"})
	check(t, "FAILURE: A offers the re-post", label == "/approve plan")
}
