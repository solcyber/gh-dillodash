package terraformapprove

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

var web = model.Repo{Owner: "acme", Name: "web"}

// TestPreflightRefreshRemembers: a head that passed is not read again
// (a second refresh whose heads all passed sends no preflight request,
// and the rows still say passed); a repo that answered 404 is not asked
// again; repos are read side by side, one request each.
func TestPreflightRefreshRemembers(t *testing.T) {
	t0 := at("2026-10-22T18:00:00Z")
	cfg := testCfg()
	cfg.TerraformApprove.PreflightWorkflow = "preflight.yml"
	cfg.TerraformApprove.Repos = []model.Repo{infra, web}
	w := New(cfg.TerraformApprove, nil)
	gh := fake.New("alice")
	webRun := pfRun(2, "completed", "success", t0)
	gh.FileRuns = map[string][]model.WorkflowRun{
		"acme/infra:preflight.yml": {pfRun(1, "completed", "success", t0)},
		"acme/web:preflight.yml":   {webRun},
	}
	prs := func() []*model.PR {
		return []*model.PR{{Repo: infra, Number: 1, State: "OPEN", HeadRefOid: pfHead}, {Repo: web, Number: 2, State: "OPEN", HeadRefOid: pfHead}}
	}
	if _, _, err := w.Refresh(context.Background(), gh, nil, prs(), nil); err != nil {
		t.Fatal(err)
	}
	if n := gh.Reads["head_runs"]; n != 2 {
		t.Fatalf("first refresh: %d reads, want one per repo", n)
	}
	again := prs()
	st, _, err := w.Refresh(context.Background(), gh, nil, again, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := gh.Reads["head_runs"]; n != 2 {
		t.Errorf("second refresh, every head passed: %d reads in all, want still 2", n)
	}
	w.Annotate(again, nil, st)
	for _, pr := range again {
		if p, ok := PreflightOf(pr, nil); !ok || p.State != PreflightPassed {
			t.Errorf("%s: %+v %v", pr.Repo, p, ok)
		}
	}

	// a repo without the workflow: asked once
	w = New(cfg.TerraformApprove, nil)
	gh = fake.New("alice")
	gh.Fail["head_runs"] = &ghapi.Error{Status: 404, Message: "Not Found"}
	one := []*model.PR{{Repo: infra, Number: 1, State: "OPEN", HeadRefOid: pfHead}}
	for i := 0; i < 3; i++ {
		if _, warns, err := w.Refresh(context.Background(), gh, nil, one, nil); err != nil || len(warns) != 0 {
			t.Fatalf("404: %v %v", err, warns)
		}
	}
	if n := gh.Reads["head_runs"]; n != 1 {
		t.Errorf("404 repo: %d reads, want 1", n)
	}
}

// TestApproveReadsPastALaggingIndex: when the workflow's head index has
// nothing for the head yet, A reads the workflow's newest runs (up to
// two pages) for it before it refuses; only a definite verdict refuses.
func TestApproveReadsPastALaggingIndex(t *testing.T) {
	t0 := at("2026-10-22T18:00:00Z")
	cfg := testCfg()
	cfg.TerraformApprove.PreflightWorkflow = "preflight.yml"
	run := func(runs []model.WorkflowRun) *wftest.App {
		app := wftest.New(cfg, "alice")
		pr := pfPR()
		app.DetailItm = pr
		app.Fake.AnyHead = pr.HeadRefOid // the head re-read before the command: unmoved
		app.Confirms = []bool{true}
		app.Fake.HeadIndexLag = true
		app.Fake.FileRuns = map[string][]model.WorkflowRun{"acme/infra:preflight.yml": runs}
		New(cfg.TerraformApprove, cfg.MaintenanceWindow).Approve(app, pr, nil)
		return app
	}
	app := run([]model.WorkflowRun{pfRun(1, "completed", "success", t0)})
	if !eq(posted(app), one(3622, "/approve "+idA)) || app.Fake.Reads["head_runs"] != 2 {
		t.Errorf("lagging index, green: posted %v, reads %v", posted(app), app.Fake.Reads)
	}
	// the head's run is on the second page of the workflow's runs
	runs := []model.WorkflowRun{pfRun(1, "completed", "success", t0)}
	for i := 0; i < 100; i++ {
		r := pfRun(int64(10+i), "completed", "success", t0.Add(time.Duration(i+1)*time.Minute))
		r.HeadSHA = fmt.Sprintf("%040d", i)
		runs = append(runs, r)
	}
	app = run(runs)
	if !eq(posted(app), one(3622, "/approve "+idA)) || app.Fake.Reads["head_runs"] != 3 {
		t.Errorf("second page: posted %v, reads %v", posted(app), app.Fake.Reads)
	}
	app = run([]model.WorkflowRun{pfRun(1, "completed", "failure", t0)})
	if len(app.Fake.CommentsPosted) != 0 || !hasLog(app, "notice:", "preflight failed on c0ffee1") {
		t.Errorf("lagging index, red: posted %v, log %v", posted(app), app.Log)
	}
	app = run(nil)
	if len(app.Fake.CommentsPosted) != 0 || !hasLog(app, "notice:", "preflight has not run on c0ffee1") {
		t.Errorf("no run after both reads: posted %v, log %v", posted(app), app.Log)
	}
}
