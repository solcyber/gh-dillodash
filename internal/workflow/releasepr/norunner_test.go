package releasepr

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestTheCardNamesTheRunnerADeployWaitsFor: a merged release whose deploy
// job no runner has picked up shows the labels on its run line, a hint
// that is not the stuck run's log advice, and a chip that says no runner;
// every card line is exactly 80 wide.
func TestTheCardNamesTheRunnerADeployWaitsFor(t *testing.T) {
	w, app, st := fixture(t, true)
	m := st.Find(model.Ident{Repo: portal, Number: 133})
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	runs := []model.WorkflowRun{{ID: 61, Name: "Deploy", Status: "queued", HeadSHA: mergedSHA, CreatedAt: now.Add(-30 * time.Minute)}}
	dep := deploys.ComputeWith(runs, nil, now, deploys.Options{NoRunnerAfter: 10 * time.Minute, Jobs: map[int64][]model.WorkflowJob{61: {{
		ID: 610, Name: "deploy", Status: "queued", CreatedAt: now.Add(-30 * time.Minute), Labels: []string{"self-hosted", "acme-gpu"},
	}}}})
	dep.SHA = mergedSHA
	m.Set(ExtDeploy, dep)
	lines := w.DetailCards(app, m, m, 80)
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text() + "\n")
		if wd := text.SegsWidth(l.Segs); wd != 80 {
			t.Errorf("card line %d wide: %q", wd, l.Text())
		}
	}
	card := b.String()
	for _, want := range []string{"no runner · 30m", "self-hosted", "acme-gpu", "run 61 waits for a runner"} {
		if !strings.Contains(card, want) {
			t.Errorf("card lacks %q:\n%s", want, card)
		}
	}
	if strings.Contains(card, "x reads its log") {
		t.Errorf("a job with no runner has no log to read:\n%s", card)
	}
	if turn := w.turn(app, m); turn.Kind != workflow.TurnRunning || turn.What != "no runner · 30m" {
		t.Errorf("turn: %+v", turn)
	}
}

// TestNoRunnerAfterSecsReachesTheCache: the release config's threshold is
// the deploy cache's.
func TestNoRunnerAfterSecsReachesTheCache(t *testing.T) {
	cfg := newCfg(false)
	cfg.ReleasePR.NoRunnerAfterSecs = 900
	if w := New(&workflow.Context{Config: cfg, Repos: cfg.Reviews.Repos}); w.deploy.NoRunnerAfter != 15*time.Minute {
		t.Errorf("no-runner threshold = %v", w.deploy.NoRunnerAfter)
	}
}
