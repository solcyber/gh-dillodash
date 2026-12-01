package deploys

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

var webPortal = model.Repo{Owner: "acme", Name: "web-portal"}

// gpuJob is a job queued age ago, asking for a self-hosted GPU runner.
func gpuJob(id int64, age time.Duration, now time.Time) model.WorkflowJob {
	return model.WorkflowJob{ID: id, Name: "deploy", Status: "queued", CreatedAt: now.Add(-age),
		Labels: []string{"self-hosted", "acme-gpu"}, RunnerGroupName: "gpu-pool"}
}

// TestNoRunnerNamesTheRunnerItWaitsFor: a job queued 30 minutes with no
// runner reads as such, with the labels and group it asks for, in place
// of the generic "queued"; the chip says no runner.
func TestNoRunnerNamesTheRunnerItWaitsFor(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	runs := []model.WorkflowRun{run(9, "deploy", "queued", "", 30*time.Minute, now)}
	o := Options{NoRunnerAfter: 10 * time.Minute, Jobs: map[int64][]model.WorkflowJob{9: {gpuJob(90, 30*time.Minute, now)}}}
	st := ComputeWith(runs, nil, now, o)
	if st.Phase != "running" || st.Text != "no runner · 30m" || st.NoRunner != 30*time.Minute {
		t.Fatalf("state: phase %q text %q no-runner %v", st.Phase, st.Text, st.NoRunner)
	}
	if len(st.Runs) != 1 {
		t.Fatalf("rows: %+v", st.Runs)
	}
	what := st.Runs[0].What
	for _, want := range []string{"self-hosted", "acme-gpu", "group gpu-pool", "no runner has picked it up in 30m"} {
		if !strings.Contains(what, want) {
			t.Errorf("row %q lacks %q", what, want)
		}
	}
	if strings.Contains(what, "queued") || strings.Contains(what, "stuck?") {
		t.Errorf("row %q still reads as the generic wait", what)
	}
}

// TestAShortQueueReadsAsUsual: a job queued 2 minutes is an ordinary
// wait; so is a job a runner has picked up, and one past the threshold
// with the check off.
func TestAShortQueueReadsAsUsual(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	runs := []model.WorkflowRun{run(9, "deploy", "queued", "", 2*time.Minute, now)}
	picked := gpuJob(91, 30*time.Minute, now)
	picked.RunnerName = "gpu-runner-1"
	for name, c := range map[string]struct {
		jobs  []model.WorkflowJob
		after time.Duration
	}{
		"two minutes":  {[]model.WorkflowJob{gpuJob(90, 2*time.Minute, now)}, 10 * time.Minute},
		"picked up":    {[]model.WorkflowJob{picked}, 10 * time.Minute},
		"check is off": {[]model.WorkflowJob{gpuJob(90, 30*time.Minute, now)}, 0},
		"no jobs read": {nil, 10 * time.Minute},
		"in progress":  {[]model.WorkflowJob{{ID: 92, Status: "in_progress", CreatedAt: now.Add(-time.Hour)}}, 10 * time.Minute},
	} {
		st := ComputeWith(runs, nil, now, Options{NoRunnerAfter: c.after, Jobs: map[int64][]model.WorkflowJob{9: c.jobs}})
		if st.Text != "deploying" || st.NoRunner != 0 || len(st.Runs) != 1 || st.Runs[0].What != "queued 2m" {
			t.Errorf("%s: text %q no-runner %v rows %+v", name, st.Text, st.NoRunner, st.Runs)
		}
	}
}

// TestNoRunnerPastStuckIsStuckWithoutTheLogAdvice: past deploy_stuck_secs
// the deploy is stuck, but the row names the runner (no "stuck?", whose
// card line sends you to a log the job never wrote).
func TestNoRunnerPastStuckIsStuckWithoutTheLogAdvice(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	runs := []model.WorkflowRun{run(9, "deploy", "queued", "", 50*time.Minute, now)}
	o := Options{NoRunnerAfter: 10 * time.Minute, Jobs: map[int64][]model.WorkflowJob{9: {gpuJob(90, 50*time.Minute, now)}}}
	st := ComputeWith(runs, nil, now, o)
	if st.Phase != "stuck" || st.Text != "no runner · 50m" || st.Runs[0].Style != Chip["stuck"] || strings.HasSuffix(st.Runs[0].What, "stuck?") {
		t.Errorf("phase %q text %q row %+v", st.Phase, st.Text, st.Runs[0])
	}
}

// TestNoRunnerNamesTheJobOfSeveral: in a run of several jobs the row says
// which job waits.
func TestNoRunnerNamesTheJobOfSeveral(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	runs := []model.WorkflowRun{run(9, "deploy", "in_progress", "", 30*time.Minute, now)}
	gpu := gpuJob(90, 20*time.Minute, now)
	gpu.Name = "render"
	o := Options{NoRunnerAfter: 10 * time.Minute, Jobs: map[int64][]model.WorkflowJob{9: {
		{ID: 89, Name: "build", Status: "completed", Conclusion: "success", RunnerName: "hosted-1"}, gpu}}}
	st := ComputeWith(runs, nil, now, o)
	if got := st.Runs[0].What; !strings.HasPrefix(got, "render: no runner has picked it up in 20m") {
		t.Errorf("row %q", got)
	}
}

// TestFetchReadsJobsOncePerQuietRun: one jobs read per run that has been
// quiet past the threshold, per fetch; none for a fresh, finished or
// waiting run, none with the check off; a failed read keeps the usual row.
func TestFetchReadsJobsOncePerQuietRun(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	sha := strings.Repeat("a", 40)
	gh := fake.New("alice")
	gh.Runs = map[string][]model.WorkflowRun{sha: {
		run(1, "deploy", "queued", "", 30*time.Minute, now),    // quiet: read
		run(2, "lint", "in_progress", "", 2*time.Minute, now),  // fresh: not read
		run(3, "test", "completed", "success", time.Hour, now), // finished: not read
		run(4, "migrate", "waiting", "", 40*time.Minute, now),  // an environment's wait: not read
	}}
	gh.Jobs = map[int64][]model.WorkflowJob{1: {gpuJob(10, 30*time.Minute, now)}}
	c := &Cache{NoRunnerAfter: 10 * time.Minute}
	ctx := context.Background()
	st, err := c.Fetch(ctx, gh, webPortal, sha, true, now)
	if err != nil {
		t.Fatal(err)
	}
	if gh.Reads["jobs"] != 1 {
		t.Errorf("jobs reads after one fetch: %d, want 1", gh.Reads["jobs"])
	}
	if st.NoRunner != 30*time.Minute {
		t.Errorf("state: %+v", st)
	}
	if _, err := c.Fetch(ctx, gh, webPortal, sha, true, now); err != nil || gh.Reads["jobs"] != 2 {
		t.Errorf("a second fetch: %d jobs reads, %v (want 2: one per fetch)", gh.Reads["jobs"], err)
	}

	gh.Fail["jobs"] = errors.New("boom")
	st, err = c.Fetch(ctx, gh, webPortal, sha, true, now)
	if err != nil || st.NoRunner != 0 || rowOf(st, 1) != "queued 30m" {
		t.Errorf("a failed jobs read: row %q no-runner %v %v", rowOf(st, 1), st.NoRunner, err)
	}
	delete(gh.Fail, "jobs")

	before := gh.Reads["jobs"]
	off := &Cache{}
	if _, err := off.Fetch(ctx, gh, webPortal, sha, true, now); err != nil || gh.Reads["jobs"] != before {
		t.Errorf("with the check off: %d jobs reads, %v", gh.Reads["jobs"]-before, err)
	}
}

// rowOf is the What of run id's row.
func rowOf(st State, id int64) string {
	for _, r := range st.Runs {
		if r.RunID == id {
			return r.What
		}
	}
	return ""
}
