package releasepr

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
)

// outcomeBody is the release job's outcome comment under heading.
func outcomeBody(heading, id string) string {
	return heading + "\n\nOutcome: `" + id + "` — deploy.yml on the merge\nMerge: " + mergedSHA +
		"\nApprover: @alice\n/release-now by @alice: customer down\nRun: https://github.com/acme/infra/actions/runs/91\n\nnext"
}

// TestDeployPendingVariantsAndReverted: the release job's two newer
// WAITING headings read as deploy waiting with their reason, not
// released (the job ends green on them), until a later outcome comment
// settles them; a release reverted at the runtime reads reverted, with
// the step that follows.
func TestDeployPendingVariantsAndReverted(t *testing.T) {
	w, app := newWF(t, true)
	t0 := utc(3, 0)
	pr := mergedRelease()
	pr.Repo, pr.Number = portal, 42
	cmd := comment(t0, `/release-now "`+reason+`"`)
	run := runAt(t0.Add(30*time.Second), "completed", "success") // the job exits 0 on a pending deploy
	for _, tc := range []struct {
		heading, why, chip string
	}{
		{"## Release merged; the deploy is WAITING: no deploy run has started yet (release-now)", PendingNoRun, "deploy waiting: no deploy run yet"},
		{"## Release merged; the deploy is WAITING: the deploy run is still running (release-now)", PendingRunning, "deploy still running"},
		{"## Release merged; the deploy is WAITING on an environment approval (release-now)", PendingEnv, "deploy waiting · D"},
	} {
		pending := comment(t0.Add(20*time.Minute), outcomeBody(tc.heading, "deploy_pending"))
		p := deriveWith(w, pr, func(tr *track) { tr.comments, tr.run = []model.Comment{cmd, pending}, run }, t0.Add(21*time.Minute))
		if p.Phase != PhasePending || p.PendingWhy != tc.why || p.Outcome != "deploy_pending" {
			t.Errorf("%s: %+v", tc.heading, p)
		}
		if got := w.progressChipText(p, ""); got != tc.chip {
			t.Errorf("%s: chip %q", tc.heading, got)
		}
		// the settle's verdict, later, is the outcome
		settled := comment(t0.Add(40*time.Minute), outcomeBody("## Released (release-now)", "verified"))
		p = deriveWith(w, pr, func(tr *track) { tr.comments, tr.run = []model.Comment{cmd, pending, settled}, run }, t0.Add(41*time.Minute))
		if p.Phase != PhaseReleased || p.PendingWhy != "" {
			t.Errorf("%s then released: %+v", tc.heading, p)
		}
		failed := comment(t0.Add(40*time.Minute), outcomeBody("## Release FAILED: the deploy did not succeed (release-now)", "deploy_failed"))
		p = deriveWith(w, pr, func(tr *track) { tr.comments, tr.run = []model.Comment{cmd, pending, failed}, run }, t0.Add(41*time.Minute))
		if p.Phase != PhaseFailed {
			t.Errorf("%s then failed: %+v", tc.heading, p)
		}
	}
	// still running: followed (its comments re-read) long after the merge,
	// with no label to say so
	pending := comment(t0.Add(20*time.Minute), outcomeBody("## Release merged; the deploy is WAITING: the deploy run is still running (release-now)", "deploy_pending"))
	p := deriveWith(w, pr, func(tr *track) { tr.comments, tr.run = []model.Comment{cmd, pending}, run }, t0.Add(21*time.Minute))
	w.mu.Lock()
	w.progress[pr.Ident()] = &track{repo: pr.Repo, number: pr.Number, cur: p}
	w.mu.Unlock()
	if !w.candidate(pr, t0.Add(3*time.Hour)) {
		t.Error("a deploy still running is no longer followed")
	}
	if tu := w.turn(app, pr); !strings.Contains(tu.What, "deploy run to end") {
		t.Errorf("turn %+v", tu)
	}

	// reverted at the runtime
	rev := comment(t0.Add(20*time.Minute), outcomeBody("## Release FAILED VERIFICATION and was REVERTED at the runtime (release-now)", "reverted"))
	p = deriveWith(w, pr, func(tr *track) { tr.comments, tr.run = []model.Comment{cmd, rev}, run }, t0.Add(21*time.Minute))
	if p.Phase != PhaseReverted || !p.Terminal || p.Outcome != "reverted" {
		t.Fatalf("reverted: %+v", p)
	}
	if got := w.progressChipText(p, ""); !strings.Contains(got, "reverted") || progressStyle(p) != "chip.fail" {
		t.Errorf("reverted chip %q", got)
	}
	w.mu.Lock()
	w.progress[pr.Ident()] = &track{repo: pr.Repo, number: pr.Number, cur: p}
	w.mu.Unlock()
	want := "reverted at the runtime — an approver merges a revert PR into main; until then a push to main redeploys this release"
	if next := text.SegsText(w.nextSegs(app, pr)); !strings.Contains(next, want) {
		t.Errorf("next line %q", next)
	}

	// the reverted label, when configured, reads the same with no comment
	w.win.RevertedLabel = "window:reverted"
	pr.Labels = model.Labels{Nodes: []model.Label{{Name: "window:reverted"}}}
	if p := deriveWith(w, pr, nil, t0.Add(time.Hour)); p.Phase != PhaseReverted {
		t.Errorf("reverted label: %+v", p)
	}
}
