package ui

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestAMergedPRWaitingForARunnerSaysSo: a core PR merged from here whose
// deploy job no runner has picked up reads "no runner · 30m" on its turn,
// not "deploying"; it is nobody's move here.
func TestAMergedPRWaitingForARunnerSaysSo(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	runs := []model.WorkflowRun{{ID: 5, Name: "deploy", Status: "queued", CreatedAt: now.Add(-30 * time.Minute)}}
	st := deploys.ComputeWith(runs, nil, now, deploys.Options{NoRunnerAfter: 10 * time.Minute, Jobs: map[int64][]model.WorkflowJob{5: {
		{ID: 50, Status: "queued", CreatedAt: now.Add(-30 * time.Minute), Labels: []string{"self-hosted", "acme-gpu"}},
	}}})
	pr := &model.PR{State: "MERGED"}
	pr.Set("deploy", st)
	if turn := (&Model{}).prTurn(pr); turn.Kind != workflow.TurnRunning || turn.What != "no runner · 30m" {
		t.Errorf("turn: %+v", turn)
	}
	st.NoRunner, st.Text = 0, "deploying"
	pr.Set("deploy", st)
	if turn := (&Model{}).prTurn(pr); turn.What != "deploying" {
		t.Errorf("an ordinary deploy: %+v", turn)
	}
}

// TestNoRunnerAfterReachesTheDeployCache: the release config's
// no_runner_after_secs is the core D key's threshold; zero turns it off,
// and without a release config the package default holds.
func TestNoRunnerAfterReachesTheDeployCache(t *testing.T) {
	if got := deployNoRunner(nil); got != deploys.NoRunnerAfter {
		t.Errorf("no config: %v", got)
	}
	if got := deployNoRunner(&config.Config{}); got != deploys.NoRunnerAfter {
		t.Errorf("no release config: %v", got)
	}
	rel := config.DefaultReleasePR()
	if got := deployNoRunner(&config.Config{ReleasePR: rel}); got != 10*time.Minute {
		t.Errorf("default release config: %v", got)
	}
	rel.NoRunnerAfterSecs = 0
	if got := deployNoRunner(&config.Config{ReleasePR: rel}); got != 0 {
		t.Errorf("turned off: %v", got)
	}
}
