package model

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
)

func runAt(name, status, conclusion string, at time.Time) CheckContext {
	c := run(name, status, conclusion)
	c.StartedAt = at
	return c
}

// TestBlockedRunningSince: BlockedState's start is set only when all a blocked PR waits for is
// required checks running whose starts are known; anything else it
// lacks (a failed or missing check, a review) leaves it zero.
func TestBlockedRunningSince(t *testing.T) {
	t0 := time.Date(2031, 4, 15, 14, 0, 0, 0, time.UTC)
	rules := BranchRules{Known: true, RequiredChecks: []string{"build", "gate"}}
	for name, tc := range map[string]struct {
		rules    BranchRules
		rollup   *Rollup
		decision string
		want     time.Time
	}{
		"one running":     {rules, rollup(0, run("build", "COMPLETED", "SUCCESS"), runAt("gate", "IN_PROGRESS", "", t0)), "APPROVED", t0},
		"earliest of two": {rules, rollup(0, runAt("build", "QUEUED", "", t0.Add(time.Minute)), runAt("gate", "IN_PROGRESS", "", t0)), "APPROVED", t0},
		"one failed":      {rules, rollup(0, run("build", "COMPLETED", "FAILURE"), runAt("gate", "IN_PROGRESS", "", t0)), "APPROVED", time.Time{}},
		"one missing":     {rules, rollup(0, runAt("gate", "IN_PROGRESS", "", t0)), "APPROVED", time.Time{}},
		"start unknown":   {rules, rollup(0, run("build", "COMPLETED", "SUCCESS"), run("gate", "IN_PROGRESS", "")), "APPROVED", time.Time{}},
		"a status":        {BranchRules{Known: true, RequiredChecks: []string{"gate"}}, rollup(0, CheckContext{Typename: "StatusContext", Context: "gate", State: "PENDING"}), "APPROVED", time.Time{}},
		"review lacking":  {BranchRules{Known: true, RequiredChecks: []string{"gate"}, Approvals: 1}, rollup(0, runAt("gate", "IN_PROGRESS", "", t0)), "REVIEW_REQUIRED", time.Time{}},
		"past the page":   {rules, rollup(80, run("build", "COMPLETED", "SUCCESS"), runAt("gate", "IN_PROGRESS", "", t0)), "APPROVED", time.Time{}},
		"all green":       {rules, rollup(0, run("build", "COMPLETED", "SUCCESS"), run("gate", "COMPLETED", "SUCCESS")), "APPROVED", time.Time{}},
	} {
		pr := &PR{ReviewDecision: tc.decision}
		pr.Commits = NewCommits(Commit{Rollup: tc.rollup})
		if _, got := BlockedState(pr, tc.rules); !got.Equal(tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

// TestStuckRunningIsAWait: an approved PR held back only by a required
// check that started minutes ago is not stuck (the check runs after every
// approval); past ChecksPatience it is.
func TestStuckRunningIsAWait(t *testing.T) {
	now := time.Date(2031, 4, 15, 14, 30, 0, 0, time.UTC)
	defer func(f func() time.Time) { clock.Now = f }(clock.Now)
	clock.Now = func() time.Time { return now }
	blockedPR := func(since time.Time) *PR {
		p := stuckPR("APPROVED", approval("bob", headSHA, now.Add(-time.Hour)))
		p.MergeStateStatus = "BLOCKED"
		p.BlockedWhy = `required check "gate" is still running`
		p.BlockedRunningSince = since
		return p
	}
	if s := StuckOf(blockedPR(now.Add(-3*time.Minute)), nil, "alice"); s.Kind != StuckNone {
		t.Errorf("3 minutes in: %+v, want not stuck", s)
	}
	if s := StuckOf(blockedPR(now.Add(-ChecksPatience-time.Minute)), nil, "alice"); s.Kind != StuckBlocked {
		t.Errorf("past patience: %+v, want blocked", s)
	}
	if s := StuckOf(blockedPR(time.Time{}), nil, "alice"); s.Kind != StuckBlocked {
		t.Errorf("start unknown: %+v, want blocked", s)
	}
	// the listing's copy stands in when the PR read lacks the rules
	listed := blockedPR(now.Add(-3 * time.Minute))
	bare := blockedPR(time.Time{})
	bare.BlockedWhy = ""
	if s := StuckOf(bare, listed, "alice"); s.Kind != StuckNone {
		t.Errorf("from the listing: %+v, want not stuck", s)
	}
}
