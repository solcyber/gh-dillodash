package releasepr

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestALaneQueuedReleaseStartsWhenItLeavesTheLane: a release posted an
// hour ago that waited in the release lane counts its countdown and its
// timeout from when it left the lane, not from the command: the last of
// a set must not read "over by" or "lost track" while it deploys.
func TestALaneQueuedReleaseStartsWhenItLeavesTheLane(t *testing.T) {
	w, _ := newWF(t, true)
	w.cfg.ServerLane = true
	t0 := utc(3, 0)
	pr := approved(makeRelease(relOpts{}), "alice")
	tr := &track{repo: pr.Repo, number: pr.Number, firstSeen: t0.Add(-time.Hour), nowPostedAt: t0.Add(-time.Hour)}
	derive := func(now time.Time) Progress {
		w.mu.Lock()
		defer w.mu.Unlock()
		p := w.derive(pr, tr, now)
		tr.set(p)
		return p
	}
	pr.Labels = model.Labels{Nodes: []model.Label{{Name: "release:now-queued"}}}
	if p := derive(t0); p.Phase != PhaseLaneQueued {
		t.Fatalf("queued: %+v", p)
	}
	pr.Labels = model.Labels{} // the lane took it
	p := derive(t0.Add(time.Minute))
	if !p.Started.Equal(t0.Add(time.Minute)) {
		t.Fatalf("left the lane at %v, started %v", t0.Add(time.Minute), p.Started)
	}
	if p = derive(t0.Add(20 * time.Minute)); !p.Started.Equal(t0.Add(time.Minute)) || p.Phase == PhaseLost {
		t.Errorf("twenty minutes on: started %v phase %q", p.Started, p.Phase)
	}
	if left := w.budgetLeft(p, t0.Add(20*time.Minute), false); left != "" && left[0] == 'o' {
		t.Errorf("budget reads %q, counted from the command", left)
	}
}
