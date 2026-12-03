package promote

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestTierRunsOfOtherBranch: the same commit pushed to another branch (or
// a tag) runs that ref's CI; it is not the tier's, and a failure there
// must not mark the tier.
func TestTierRunsOfOtherBranch(t *testing.T) {
	all := []model.WorkflowRun{
		{Name: "CI", Path: ".github/workflows/ci.yml", Event: "push", HeadBranch: "hotfix-1", Status: "completed", Conclusion: "failure"},
		{Name: "CI", Path: ".github/workflows/ci.yml", Event: "push", HeadBranch: "stage", Status: "completed", Conclusion: "success"},
		{Name: "Deploy", Path: ".github/workflows/deploy.yml", Event: "workflow_run", HeadBranch: "stage", Status: "completed", Conclusion: "success"},
	}
	got := tierRunsOf(all, "stage")
	if len(got) != 2 || got[0].Conclusion != "success" || got[1].Name != "Deploy" {
		t.Errorf("got %+v, want stage's CI (success) and the deploy", got)
	}
	// a run that names no branch still counts
	got = tierRunsOf([]model.WorkflowRun{{Name: "CI", Event: "push", Status: "completed", Conclusion: "failure"}}, "stage")
	if len(got) != 1 {
		t.Errorf("a run with no head branch was dropped: %+v", got)
	}
}
