package releasepr

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// The release lane's words on a release it queued.
const (
	laneHeldAhead = "**Held:** `rel:web-portal#40` ahead of it in the release lane ended `deploy_failed` " +
		"(https://github.com/acme/infra/actions/runs/77), so this release did not start (stop the rest). " +
		"Its approval stands. To release it, post a new `/release-now \"<reason>\"` (dillodash: A)."
	laneHeldCrash = "**Held:** the release lane crashed (`the run timed out`) (https://github.com/acme/infra/actions/runs/78) " +
		"before it reached this release. Nothing ahead of it failed, and its approval and place in the lane stand: " +
		"re-running the lane resumes it with no new `/release-now`, and so does the next `/release-now` on any release PR."
	laneResumed = "**Resumed:** the release lane picked this release up again after its crash. Its `/release-now` stands; " +
		"it starts at its turn in lane order."
	laneWaiting = "**Waiting:** `rel:web-portal#40` ahead of it in the release lane is `deploy_pending`: its deploy run was " +
		"still running when the apply workflow stopped waiting. The lane waits up to 60 min for its outcome; this " +
		"release starts only if that is `verified`."
)

// TestLaneWords: a held release shows the lane's own cause; a crash hold
// the lane resumes by itself is not the viewer's move and urges no second
// command; a resume clears the hold; a wait behind a deploy-pending
// release says so.
func TestLaneWords(t *testing.T) {
	w, app := newWF(t, true)
	w.cfg.ServerLane = true
	t0 := utc(3, 0)
	pr := approved(makeRelease(relOpts{}), "alice")
	cmd := comment(t0.Add(-20*time.Minute), `/release-now "`+reason+`"`)
	held := model.Labels{Nodes: []model.Label{{Name: "release:held"}}}
	queued := model.Labels{Nodes: []model.Label{{Name: "release:now-queued"}}}
	thread := func(bodies ...string) func(*track) {
		return func(tr *track) {
			tr.comments = []model.Comment{cmd}
			for i, b := range bodies {
				tr.comments = append(tr.comments, comment(t0.Add(time.Duration(i-10)*time.Minute), b))
			}
		}
	}
	turnOf := func(p Progress) workflow.Turn {
		w.mu.Lock()
		w.progress[pr.Ident()] = &track{repo: pr.Repo, number: pr.Number, cur: p}
		w.mu.Unlock()
		return w.turn(app, pr)
	}

	pr.Labels = held
	p := deriveWith(w, pr, thread(laneHeldAhead), t0)
	if p.Phase != PhaseHeld || !strings.HasPrefix(p.Detail, "rel:web-portal#40 ahead of it in the release lane ended deploy_failed —") || p.LaneResumes {
		t.Errorf("held behind a failure: %+v", p)
	}
	if tu := turnOf(p); tu.Kind != workflow.TurnYou || tu.Key != "A" {
		t.Errorf("a hold behind a failure is the viewer's: %+v", tu)
	}

	p = deriveWith(w, pr, thread(laneHeldCrash), t0)
	if p.Phase != PhaseHeld || !p.LaneResumes || !strings.HasPrefix(p.Detail, "the release lane crashed —") || strings.Contains(p.Detail, "A releases") {
		t.Errorf("crash hold: %+v", p)
	}
	if got := w.progressChipText(p, ""); strings.Contains(got, "A") {
		t.Errorf("crash hold chip urges A: %q", got)
	}
	if tu := turnOf(p); tu.Kind != workflow.TurnOthers || !strings.Contains(tu.What, "release lane") {
		t.Errorf("a crash hold the lane resumes is not the viewer's: %+v", tu)
	}

	// resumed, the held label not yet swapped: queued again
	p = deriveWith(w, pr, thread(laneHeldCrash, laneResumed), t0)
	if p.Phase != PhaseLaneQueued || !strings.Contains(p.Detail, "resumed") {
		t.Errorf("resumed: %+v", p)
	}
	pr.Labels = queued
	p = deriveWith(w, pr, thread(laneHeldCrash, laneResumed), t0)
	if p.Phase != PhaseLaneQueued {
		t.Errorf("resumed, relabeled: %+v", p)
	}

	p = deriveWith(w, pr, thread(laneWaiting), t0)
	if p.Phase != PhaseLaneQueued || p.Detail != "waiting behind rel:web-portal#40 (deploy pending)" {
		t.Errorf("waiting: %+v", p)
	}

	// a person's copy is not the lane's
	pr.Labels = held
	p = deriveWith(w, pr, func(tr *track) {
		tr.comments = []model.Comment{cmd, {Author: model.Actor{Login: "mallory"}, CreatedAt: t0.Add(-time.Minute), Body: laneResumed}}
	}, t0)
	if p.Phase != PhaseHeld {
		t.Errorf("a person's Resumed: %+v", p)
	}
}
