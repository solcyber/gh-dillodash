package releasepr

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestLaneWaitClearsOnTheVerdict: "waiting behind X (deploy pending)"
// holds only until X has its verdict; after it the release reads plain
// queued in lane until its own run shows.
func TestLaneWaitClearsOnTheVerdict(t *testing.T) {
	w, _ := newWF(t, true)
	w.cfg.ServerLane = true
	t0 := utc(3, 0)
	pr := approved(makeRelease(relOpts{}), "alice")
	pr.Labels = model.Labels{Nodes: []model.Label{{Name: "release:now-queued"}}}
	thread := func(tr *track) {
		tr.comments = []model.Comment{comment(t0.Add(-20*time.Minute), `/release-now "`+reason+`"`), comment(t0.Add(-10*time.Minute), laneWaiting)}
	}
	ahead := model.Repo{Owner: "acme", Name: "web-portal"}
	setAhead := func(p Progress) {
		w.mu.Lock()
		w.progress[(&model.PR{Repo: ahead, Number: 40}).Ident()] = &track{repo: ahead, number: 40, cur: p}
		w.mu.Unlock()
	}
	setAhead(Progress{Phase: PhasePending, Terminal: true, Since: t0.Add(-15 * time.Minute)})
	if p := deriveWith(w, pr, thread, t0); !strings.HasPrefix(p.Detail, "waiting behind rel:web-portal#40") {
		t.Errorf("still pending: %+v", p)
	}
	setAhead(Progress{Phase: PhaseReleased, Terminal: true, Since: t0.Add(-time.Minute)})
	if p := deriveWith(w, pr, thread, t0); p.Phase != PhaseLaneQueued || strings.Contains(p.Detail, "waiting behind") {
		t.Errorf("the one ahead released: %+v", p)
	}
	setAhead(Progress{Phase: PhaseFailed, Terminal: true, Since: t0.Add(-time.Minute)})
	if p := deriveWith(w, pr, thread, t0); strings.Contains(p.Detail, "waiting behind") {
		t.Errorf("the one ahead failed: %+v", p)
	}
}
