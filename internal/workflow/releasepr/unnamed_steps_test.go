package releasepr

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// tailSteps is a release job whose steps between the named ones carry
// no phase word: a token after the approval, a revert gate and a role
// for the records after verify.
var tailSteps = []string{
	"Inspect dispatch payload",
	"Re-validate the approval from the release PR",
	"Registry facts",
	"Merge the release PR (merge commit, named head)",
	"Approve the environment deployments of that merge",
	"Reader app token",
	"Wait for the deploy",
	"Verify (alarms after the settle)",
	"Revert gate (window mode, before the deadline)",
	"Re-assume the deploy role (records)",
	"Outcome, labels, event and comment",
}

// tailJob is the job with step n running (failed when fail), the
// steps before it done.
func tailJob(n int, start time.Time, fail bool) *model.WorkflowJob {
	j := &model.WorkflowJob{ID: 5, RunID: 91, Name: "app release", Status: "in_progress", RunAttempt: 1, StartedAt: start}
	for i, name := range tailSteps {
		s := model.WorkflowStep{Number: i + 1, Name: name, StartedAt: start.Add(time.Duration(i) * time.Second)}
		switch {
		case i < n:
			s.Status, s.Conclusion, s.CompletedAt = "completed", "success", s.StartedAt.Add(time.Second)
		case i == n && fail:
			s.Status, s.Conclusion, s.CompletedAt = "completed", "failure", s.StartedAt.Add(time.Second)
			j.Status, j.Conclusion, j.CompletedAt = "completed", "failure", s.CompletedAt
		case i == n:
			s.Status = "in_progress"
		default:
			s.Status = "queued"
		}
		j.Steps = append(j.Steps, s)
	}
	return j
}

// TestAnUnnamedStepKeepsThePhaseBeforeIt: a step no phase word names
// belongs to the phase of the step before it, so the rail never goes
// back to setup mid-run and a failure there names the phase it died in.
// Before the first named step, it is setup.
func TestAnUnnamedStepKeepsThePhaseBeforeIt(t *testing.T) {
	w, _ := newWF(t, true)
	t0 := utc(3, 0)
	pr := approved(makeRelease(relOpts{}), "alice")
	run := runAt(t0.Add(30*time.Second), "in_progress", "")
	start := t0.Add(45 * time.Second)
	want := map[int]string{0: PhaseSetup, 2: PhaseValidating, 5: PhaseApproving, 8: PhaseVerifying, 9: PhaseVerifying, 10: PhaseFinishing}
	for n, ph := range want {
		job := tailJob(n, start, false)
		p := deriveWith(w, pr, func(tr *track) { tr.nowPostedAt, tr.run, tr.job = t0, run, job }, t0.Add(5*time.Minute))
		if p.Phase != ph || p.Detail != tailSteps[n] {
			t.Errorf("step %d (%s) running: phase %s, want %s", n, tailSteps[n], p.Phase, ph)
		}
	}
	failed := runAt(t0.Add(30*time.Second), "completed", "failure")
	job := tailJob(9, start, true)
	p := deriveWith(w, pr, func(tr *track) { tr.nowPostedAt, tr.run, tr.job = t0, failed, job }, t0.Add(time.Hour))
	if p.Phase != PhaseFailed || p.FailPhase != PhaseVerifying || p.Detail != "at verifying" {
		t.Errorf("failed at the records role: %+v", p)
	}
	if got := StepPhase("Something new entirely"); got != PhaseSetup {
		t.Errorf("StepPhase of an unnamed step alone = %s, want setup", got)
	}
}
