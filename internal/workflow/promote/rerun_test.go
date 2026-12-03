package promote

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

// onStageWithRuns is one change on stage (unit #301, commit s301) whose runs are
// runs, read by a first refresh.
func onStageWithRuns(t *testing.T, runs ...model.WorkflowRun) (*Workflow, *wftest.App) {
	t.Helper()
	w, app := newWF(t)
	app.Fake.Promote = map[model.Repo]ghapi.PromoteSet{web: {
		StageMerged: []*model.PR{merged(301, "stage", "promote/150-stage", "Promote #150 to stage", "s301", 2)},
	}}
	app.Fake.Compares = map[string]ghapi.CompareResult{"main...stage": compare(301)}
	app.Fake.Runs = map[string][]model.WorkflowRun{"s301": runs}
	refresh(t, w, app)
	return w, app
}

func stageChip(t *testing.T, w *Workflow, app *wftest.App) string {
	t.Helper()
	c := state(app).Changes()[0]
	s, _ := w.deployChip(app, c)
	return s
}

func ci(id int64, event, status, conclusion string) model.WorkflowRun {
	return model.WorkflowRun{ID: id, Name: "ci", Path: ".github/workflows/ci.yml", Event: event, Status: status, Conclusion: conclusion, HeadSHA: "s301"}
}

// TestARerunThatPassesClearsTheFailure: "re-run failed jobs" keeps the run
// id. The cached failure is read again on the next refresh, not trusted.
func TestARerunThatPassesClearsTheFailure(t *testing.T) {
	w, app := onStageWithRuns(t, ci(7, "push", "completed", "failure"))
	if s := stageChip(t, w, app); !strings.HasSuffix(s, "stage ci") {
		t.Fatalf("attempt 1 failed: chip %q", s)
	}
	if d, _ := deployOf(state(app).Changes()[0].Runs); d != DeployFailed {
		t.Fatalf("attempt 1: deploy %v, want failed", d)
	}
	app.Fake.Runs["s301"] = []model.WorkflowRun{ci(7, "push", "completed", "success")} // attempt 2, same id
	refresh(t, w, app)
	if d, _ := deployOf(state(app).Changes()[0].Runs); d != DeployOK {
		t.Errorf("after the re-run passed: deploy %v, want ok (the failure was cached)", d)
	}
}

// TestAPassingCommitIsCachedForTheRecheck: green and settled is trusted
// for runsRecheck, then read again.
func TestAPassingCommitIsCachedForTheRecheck(t *testing.T) {
	w, app := onStageWithRuns(t, ci(7, "push", "completed", "success"))
	before := app.Fake.Reads["workflow_runs"]
	refresh(t, w, app)
	if got := app.Fake.Reads["workflow_runs"] - before; got != 0 {
		t.Errorf("a settled, passing commit was read again: %d reads", got)
	}
	clock.Now = func() time.Time { return now.Add(runsRecheck + time.Second) }
	refresh(t, w, app)
	if got := app.Fake.Reads["workflow_runs"] - before; got != 1 {
		t.Errorf("after runsRecheck: %d reads, want 1", got)
	}
}

// TestManualRefreshReadsSettledRuns: r flushes the cache (Flusher).
func TestManualRefreshReadsSettledRuns(t *testing.T) {
	w, app := onStageWithRuns(t, ci(7, "push", "completed", "success"))
	var f workflow.Flusher = w
	before := app.Fake.Reads["workflow_runs"]
	f.Flush()
	refresh(t, w, app)
	if got := app.Fake.Reads["workflow_runs"] - before; got != 1 {
		t.Errorf("after Flush: %d reads, want 1", got)
	}
}

// TestAPullRequestRunDoesNotShadowThePushRun: a release PR from stage has
// the same head commit and head branch; its canceled CI is not stage's.
func TestAPullRequestRunDoesNotShadowThePushRun(t *testing.T) {
	pr := ci(9, "pull_request", "completed", "cancelled")
	pr.HeadBranch = "stage"
	push := ci(8, "push", "completed", "success")
	push.HeadBranch = "stage"
	w, app := onStageWithRuns(t, pr, push) // newest first: the PR's run is newer
	runs := state(app).Changes()[0].Runs
	if len(runs) != 1 || runs[0].ID != 8 {
		t.Fatalf("runs %+v, want the push run alone", runs)
	}
	if d, _ := deployOf(runs); d != DeployOK {
		t.Errorf("deploy %v, want ok", d)
	}
	if s := stageChip(t, w, app); strings.Contains(s, "ci") {
		t.Errorf("chip %q names the PR's run", s)
	}
}

// TestACanceledRunIsSupersededOrSurfaced: a canceled run gives way to an
// older run of the same workflow that completed; alone, it reads
// canceled (not failed) and is surfaced: nothing is coming by itself.
func TestACanceledRunIsSupersededOrSurfaced(t *testing.T) {
	_, app := onStageWithRuns(t, ci(9, "push", "completed", "cancelled"), ci(8, "push", "completed", "success"))
	if runs := state(app).Changes()[0].Runs; len(runs) != 1 || runs[0].ID != 8 {
		t.Fatalf("runs %+v, want the passing run", runs)
	}
	w, app := onStageWithRuns(t, ci(9, "push", "completed", "cancelled"))
	if d, _ := deployOf(state(app).Changes()[0].Runs); d != DeployCanceled {
		t.Fatalf("lone canceled: deploy %v, want canceled", d)
	}
	if s := stageChip(t, w, app); !strings.Contains(s, "stage canceled ci") {
		t.Errorf("chip %q", s)
	}
	if where, _ := w.whereChip(state(app).Changes()[0]); !strings.Contains(where, "deploy canceled") {
		t.Errorf("where chip %q", where)
	}
	if tn := w.turn(app, state(app).Changes()[0]); tn.Kind != workflow.TurnFailed || !strings.Contains(tn.What, "deploy canceled") {
		t.Errorf("turn %+v: a lone canceled deploy is surfaced", tn)
	}
}

// TestASkippedRunGivesWay: a deploy on workflow_run that a PR's CI set off
// skips every job; it must not stand in for the push's deploy (failed or
// waiting) as a pass.
func TestASkippedRunGivesWay(t *testing.T) {
	skipped := ci(9, "workflow_run", "completed", "skipped")
	_, app := onStageWithRuns(t, skipped, ci(8, "workflow_run", "completed", "failure"))
	if d, _ := deployOf(state(app).Changes()[0].Runs); d != DeployFailed {
		t.Errorf("a newer skipped run hid the failed deploy: %v", d)
	}
}

// TestPagesIsADeploy: GitHub's Pages run is dynamic, and still the tier's
// deploy; other dynamic runs are not.
func TestPagesIsADeploy(t *testing.T) {
	pages := model.WorkflowRun{ID: 5, Name: "pages build and deployment", Path: "dynamic/pages/pages-build-deployment", Event: "dynamic", Status: "completed", Conclusion: "failure", HeadSHA: "s301"}
	bot := model.WorkflowRun{ID: 6, Name: "Dependabot Updates", Path: "dynamic/dependabot/dependabot-updates", Event: "dynamic", Status: "completed", Conclusion: "failure", HeadSHA: "s301"}
	_, app := onStageWithRuns(t, pages, bot)
	runs := state(app).Changes()[0].Runs
	if len(runs) != 1 || runs[0].ID != 5 {
		t.Errorf("runs %+v, want Pages alone", runs)
	}
}

// TestRunsOfChangesThatLeftArePruned: the cache holds only listed commits.
func TestRunsOfChangesThatLeftArePruned(t *testing.T) {
	w, app := onStageWithRuns(t, ci(7, "push", "completed", "success"))
	w.mu.Lock()
	w.runs[runsKey(web, "gone", "stage")] = runsCached{settled: true, at: now}
	w.mu.Unlock()
	refresh(t, w, app)
	w.mu.Lock()
	_, stale := w.runs[runsKey(web, "gone", "stage")]
	_, kept := w.runs[runsKey(web, "s301", "stage")]
	w.mu.Unlock()
	if stale || !kept {
		t.Errorf("after a refresh: gone cached %v, s301 cached %v", stale, kept)
	}
}

// TestAFailingPullRequestRunIsNotTheTiersCI: the PR's own CI failing (or
// still running) on the tier's head says nothing about the tier's push CI.
func TestAFailingPullRequestRunIsNotTheTiersCI(t *testing.T) {
	for _, pr := range []model.WorkflowRun{
		ci(9, "pull_request", "completed", "failure"),
		ci(9, "pull_request_target", "in_progress", ""),
		ci(9, "dynamic", "completed", "failure"),
	} {
		_, app := onStageWithRuns(t, pr, ci(8, "push", "completed", "success"))
		if d, _ := deployOf(state(app).Changes()[0].Runs); d != DeployOK {
			t.Errorf("%s %s run beside a passing push: deploy %v, want ok", pr.Event, pr.Status, d)
		}
	}
}
