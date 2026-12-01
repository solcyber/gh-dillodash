package releasepr

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestAMergeAfterARefusalIsNotARefusal: the release job refused the
// command, then the PR was merged anyway (by hand, outside the release
// job). The row must say so: merged, not released, nothing verified it.
// It read "release refused", which hid the merge.
func TestAMergeAfterARefusalIsNotARefusal(t *testing.T) {
	w, app := newWF(t, true)
	t0 := utc(3, 0)
	pr := approved(makeRelease(relOpts{}), "alice")
	refusal := comment(t0.Add(15*time.Second), "**/release-now refused:** acme/web-portal release is BLOCKED by gate 4 (new coverage misses). Fix it on stage and re-cut.")
	cmd := comment(t0, `/release-now "the fix is waiting"`)
	withThread := func(tr *track) { tr.comments = []model.Comment{cmd, refusal} }

	// refused, still open: refused
	if p := deriveWith(w, pr, withThread, t0.Add(time.Minute)); p.Phase != PhaseRefused {
		t.Fatalf("open: %+v", p)
	}
	// merged after the refusal: merged, not released
	merged := t0.Add(98 * time.Second)
	pr.State, pr.MergedAt = "MERGED", &merged
	p := deriveWith(w, pr, withThread, t0.Add(2*time.Minute))
	if p.Phase != PhaseBypassed || !p.Terminal || !strings.Contains(p.Detail, "outside the release job") || !strings.Contains(p.Detail, "BLOCKED by gate 4") {
		t.Fatalf("merged after the refusal: %+v", p)
	}
	if got := w.progressChipText(p, ""); !strings.Contains(got, "merged, not released") || progressStyle(p) != "chip.fail" {
		t.Errorf("chip %q style %s", got, progressStyle(p))
	}
	w.mu.Lock()
	w.progress[pr.Ident()] = &track{repo: pr.Repo, number: pr.Number, cur: p}
	w.mu.Unlock()
	if tu := w.turn(app, pr); tu.Kind != workflow.TurnFailed || !strings.Contains(tu.What, "merged outside the release job") {
		t.Errorf("turn %+v", tu)
	}
	if next := text.SegsText(w.nextSegs(app, pr)); strings.Contains(next, "re-runs") || !strings.Contains(next, "nothing verified it") {
		t.Errorf("next line %q", next)
	}
	// merged before the refusal landed (the refusal is about an older
	// command): still the refusal's story
	early := t0.Add(5 * time.Second)
	pr.MergedAt = &early
	if p := deriveWith(w, pr, withThread, t0.Add(2*time.Minute)); p.Phase == PhaseBypassed {
		t.Errorf("merged before the refusal reads bypassed: %+v", p)
	}
}
