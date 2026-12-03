package terraformapprove

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestPlannedHeadDecidesStaleness: in the list (no head plan runs read),
// a digest's staleness rested on the head commit's date. A commit made
// before a digest but pushed after it left the older head's plan looking
// live. The plan-set trailer records the head each run planned; when it
// names the plan, the sha decides.
func TestPlannedHeadDecidesStaleness(t *testing.T) {
	cfg := testCfg().TerraformApprove
	// the head commit is dated 18:00; the digest (18:10) planned oldSHA,
	// and the head was pushed later
	d := comment(digest("prod/09-x", idA, 0, 100, ""))
	trailer := comment(planSet(oldSHA, member{"prod/09-x", idA, 0}))
	c := ExtractPlanCandidates(makePR([]model.Comment{d, trailer}, headSHA), cfg)[0]
	check(t, "planned for an older head: superseded, whatever the dates", c.State == StateSuperseded)

	trailer = comment(planSet(headSHA, member{"prod/09-x", idA, 0}))
	c = ExtractPlanCandidates(makePR([]model.Comment{d, trailer}, headSHA), cfg)[0]
	check(t, "planned for the head: live", c.State == StateLive)

	// a person's trailer is not the bot's word
	fake := commentBy("mallory", planSet(headSHA, member{"prod/09-x", idA, 0}), "2026-10-22T18:10:00Z")
	early := commentAt(digest("prod/09-x", idA, 0, 100, ""), "2026-10-22T17:50:00Z")
	c = ExtractPlanCandidates(makePR([]model.Comment{early, fake}, headSHA), cfg)[0]
	check(t, "no bot trailer: the date still decides", c.State == StateSuperseded)
	c = ExtractPlanCandidates(makePR([]model.Comment{d}, headSHA), cfg)[0]
	check(t, "no trailer, digest after the head commit: live", c.State == StateLive)
}
