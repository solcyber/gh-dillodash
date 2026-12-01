package promote

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestATierDeployWithNoRunnerSaysSo: a stage run quiet past the threshold
// gets one jobs read; a job no runner has picked up names the runner it
// asks for on the chip and the turn.
func TestATierDeployWithNoRunnerSaysSo(t *testing.T) {
	queued := ci(7, "push", "queued", "")
	queued.CreatedAt, queued.UpdatedAt = now.Add(-30*time.Minute), now.Add(-30*time.Minute)
	w, app := onStageWithRuns(t)
	app.Fake.Runs["s301"] = []model.WorkflowRun{queued}
	app.Fake.Jobs = map[int64][]model.WorkflowJob{7: {{ID: 70, Name: "deploy", Status: "queued",
		Labels: []string{"self-hosted", "acme-gpu"}, CreatedAt: now.Add(-30 * time.Minute)}}}
	w.Flush()
	before := app.Fake.Reads["jobs"]
	refresh(t, w, app)
	if got := app.Fake.Reads["jobs"] - before; got != 1 {
		t.Fatalf("jobs reads = %d, want 1", got)
	}
	c := state(app).Changes()[0]
	if s := stageChip(t, w, app); !strings.Contains(s, "stage no runner · 30m") {
		t.Errorf("chip %q", s)
	}
	if tu := w.turn(app, c); !strings.Contains(tu.What, "self-hosted, acme-gpu") {
		t.Errorf("turn %q lacks the labels", tu.What)
	}

	// a run queued two minutes reads as usual, with no jobs read
	queued.CreatedAt, queued.UpdatedAt = now.Add(-2*time.Minute), now.Add(-2*time.Minute)
	app.Fake.Runs["s301"] = []model.WorkflowRun{queued}
	before = app.Fake.Reads["jobs"]
	refresh(t, w, app)
	if got := app.Fake.Reads["jobs"] - before; got != 0 {
		t.Errorf("a fresh run read its jobs (%d)", got)
	}
	if s := stageChip(t, w, app); !strings.Contains(s, "stage deploying") {
		t.Errorf("fresh: chip %q", s)
	}
}
