package deploys

import (
	"context"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestAStuckRunOutranksOneWaitingForARunner: run A has a runner and has
// hung for 50 minutes, run B waits 12 minutes for a runner. The chip is
// A's: its log is what to read.
func TestAStuckRunOutranksOneWaitingForARunner(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	hung := run(1, "apply", "in_progress", "", 50*time.Minute, now)
	starvedRun := run(2, "gpu-check", "queued", "", 50*time.Minute, now)
	o := Options{NoRunnerAfter: 10 * time.Minute, Jobs: map[int64][]model.WorkflowJob{2: {gpuJob(20, 12*time.Minute, now)}}}
	st := ComputeWith([]model.WorkflowRun{hung, starvedRun}, nil, now, o)
	if st.Phase != "stuck" || st.Text != "stuck? 50m" {
		t.Errorf("hung beside starved: phase %q text %q", st.Phase, st.Text)
	}
	// the starved run alone, past stuck: the chip says no runner
	st = ComputeWith([]model.WorkflowRun{starvedRun}, nil, now, o)
	if st.Phase != "stuck" || st.Text != "no runner · 12m" {
		t.Errorf("starved alone: phase %q text %q", st.Phase, st.Text)
	}
}

// TestAHeldBackJobIsNotStarved: a queued job whose sibling with the same
// labels is at work waits for that runner (max-parallel, a concurrency
// group), not for one that never comes.
func TestAHeldBackJobIsNotStarved(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	busy := gpuJob(30, 40*time.Minute, now)
	busy.Status, busy.RunnerName = "in_progress", "gpu-runner-1"
	held := gpuJob(31, 30*time.Minute, now)
	if _, _, ok := Starved([]model.WorkflowJob{busy, held}, now, 10*time.Minute); ok {
		t.Error("a job held behind a busy sibling of the same kind reads as starved")
	}
	other := gpuJob(32, 30*time.Minute, now)
	other.Labels = []string{"self-hosted", "acme-arm"}
	if _, _, ok := Starved([]model.WorkflowJob{busy, other}, now, 10*time.Minute); !ok {
		t.Error("a job asking for another kind of runner is starved whatever its siblings do")
	}
}

// TestTheJobsMemoSkipsAQuietRunThatHasItsRunner: a long deploy with its
// runner is read once, not on every poll, while its run does not change;
// a job still waiting for a runner is read every time.
func TestTheJobsMemoSkipsAQuietRunThatHasItsRunner(t *testing.T) {
	now := time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC)
	gh := fake.New("alice")
	r := run(5, "apply", "in_progress", "", 40*time.Minute, now)
	working := gpuJob(50, 40*time.Minute, now)
	working.Status, working.RunnerName = "in_progress", "gpu-runner-1"
	gh.Jobs = map[int64][]model.WorkflowJob{5: {working}}
	var m JobsMemo
	for i := 0; i < 3; i++ {
		if _, err := m.Read(context.Background(), gh, webPortal, r, now); err != nil {
			t.Fatal(err)
		}
	}
	if got := gh.Reads["jobs"]; got != 1 {
		t.Errorf("a quiet run with its runner: %d jobs reads, want 1", got)
	}
	r.UpdatedAt = r.UpdatedAt.Add(time.Minute) // the run moved: read again
	m.Read(context.Background(), gh, webPortal, r, now)
	if got := gh.Reads["jobs"]; got != 2 {
		t.Errorf("after the run changed: %d reads, want 2", got)
	}
	gh.Jobs[6] = []model.WorkflowJob{gpuJob(60, 30*time.Minute, now)}
	q := run(6, "gpu", "queued", "", 30*time.Minute, now)
	m.Read(context.Background(), gh, webPortal, q, now)
	m.Read(context.Background(), gh, webPortal, q, now)
	if got := gh.Reads["jobs"]; got != 4 {
		t.Errorf("a job waiting for a runner is read each time: %d reads, want 4", got)
	}
}
