package releasepr

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestACanceledReleaseReadsCanceled: the phase a canceled release shows is
// US English, and it ends with a neutral mark, not the pass mark: nothing
// was released.
func TestACanceledReleaseReadsCanceled(t *testing.T) {
	if PhaseCanceled != "canceled" || !Terminal(PhaseCanceled) {
		t.Fatalf("PhaseCanceled = %q, terminal %v", PhaseCanceled, Terminal(PhaseCanceled))
	}
	w, app := newWF(t, true)
	pr := approved(makeRelease(relOpts{}), "alice")
	for _, phase := range []string{PhaseCanceled, PhaseNotRun, PhaseLost} {
		w.mu.Lock()
		w.progress[pr.Ident()] = &track{repo: pr.Repo, number: pr.Number, cur: Progress{Phase: phase, Terminal: true}}
		w.mu.Unlock()
		tu := w.turn(app, pr)
		if tu.Kind != workflow.TurnDone || !tu.Stopped || tu.What != phase {
			t.Errorf("%s: turn %+v, want a stopped TurnDone", phase, tu)
		}
		next := text.SegsText(w.nextSegs(app, pr))
		if strings.Contains(next, glyphs.G("pass")) || !strings.Contains(next, glyphs.G("skip")+" "+phase) {
			t.Errorf("%s: next line %q, want the neutral mark", phase, next)
		}
	}
	// a released one keeps the pass mark
	if tu := (workflow.Turn{Kind: workflow.TurnDone, What: "released"}); tu.DoneGlyph() != "pass" {
		t.Errorf("released: glyph %q", tu.DoneGlyph())
	}
}
