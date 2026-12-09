package terraformapprove

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

const pfHead = "c0ffee1" + "000000000000000000000000000000000"

func pfRun(id int64, status, conclusion string, created time.Time) model.WorkflowRun {
	return model.WorkflowRun{ID: id, Path: ".github/workflows/preflight.yml", HeadSHA: pfHead,
		Status: status, Conclusion: conclusion, CreatedAt: created}
}

// TestPreflightState: any success passes; else the newest attempt
// decides, a canceled or skipped run giving way to an older one that did
// something; none that did is missing.
func TestPreflightState(t *testing.T) {
	t0 := at("2026-10-22T18:00:00Z")
	later := t0.Add(time.Minute)
	for _, c := range []struct {
		name string
		runs []model.WorkflowRun
		want string
	}{
		{"none", nil, PreflightMissing},
		{"an old success beside a newer failure", []model.WorkflowRun{pfRun(2, "completed", "failure", later), pfRun(1, "completed", "success", t0)}, PreflightPassed},
		{"newest running", []model.WorkflowRun{pfRun(2, "in_progress", "", later), pfRun(1, "completed", "failure", t0)}, PreflightRunning},
		{"queued", []model.WorkflowRun{pfRun(1, "queued", "", t0)}, PreflightRunning},
		{"a canceled run gives way", []model.WorkflowRun{pfRun(2, "completed", "cancelled", later), pfRun(1, "completed", "failure", t0)}, PreflightFailed},
		{"a skipped run gives way", []model.WorkflowRun{pfRun(2, "completed", "skipped", later), pfRun(1, "in_progress", "", t0)}, PreflightRunning},
		{"only canceled", []model.WorkflowRun{pfRun(1, "completed", "cancelled", t0)}, PreflightMissing},
		{"timed out", []model.WorkflowRun{pfRun(1, "completed", "timed_out", t0)}, PreflightFailed},
	} {
		if got := preflightState(c.runs); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// a re-run of an older run is its newest attempt
	old := pfRun(1, "in_progress", "", t0)
	old.RunStartedAt = later.Add(time.Minute)
	if got := preflightState([]model.WorkflowRun{pfRun(2, "completed", "failure", later), old}); got != PreflightRunning {
		t.Errorf("re-run: %s", got)
	}
	// only the preflight workflow's runs count
	plan := pfRun(9, "completed", "success", later)
	plan.Path = ".github/workflows/plan.yml"
	if p := preflightFromHeadRuns([]model.WorkflowRun{plan, pfRun(1, "completed", "failure", t0)}, "preflight.yml", pfHead); p.State != PreflightFailed || p.SHA != pfHead {
		t.Errorf("filtered by workflow: %+v", p)
	}
}

func pfPR() *model.PR {
	return makePR([]model.Comment{comment(digest("prod/07-warehouse", idA, 0, 100, ""))}, pfHead)
}

// TestApproveWaitsForPreflight: A posts nothing while preflight is not
// green on the head, and says why; an unknown verdict is read (once)
// before posting, never guessed; a known pass is not read again.
func TestApproveWaitsForPreflight(t *testing.T) {
	t0 := at("2026-10-22T18:00:00Z")
	cfg := testCfg()
	cfg.TerraformApprove.PreflightWorkflow = "preflight.yml"

	for _, c := range []struct {
		name  string
		runs  []model.WorkflowRun
		says  string
		reads int
	}{
		{"running", []model.WorkflowRun{pfRun(1, "in_progress", "", t0)}, "preflight is still running on c0ffee1 — the validator refuses /approve until it passes", 1},
		{"failed", []model.WorkflowRun{pfRun(1, "completed", "failure", t0)}, "preflight failed on c0ffee1 — fix and push", 1},
		{"missing", nil, "preflight has not run on c0ffee1", 2},
	} {
		app := wftest.New(cfg, "alice")
		pr := pfPR()
		app.DetailItm = pr
		app.Fake.AnyHead = pr.HeadRefOid // the head re-read before the command: unmoved
		app.Confirms = []bool{true}
		app.Fake.FileRuns = map[string][]model.WorkflowRun{"acme/infra:preflight.yml": c.runs}
		w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
		if !w.Approve(app, pr, nil) {
			t.Fatalf("%s: not handled", c.name)
		}
		if len(app.Fake.CommentsPosted) != 0 || len(app.Fake.Approvals) != 0 || len(app.Questions) != 0 {
			t.Errorf("%s: posted %v, asked %v", c.name, posted(app), app.Questions)
		}
		if !hasLog(app, "notice:", c.says) {
			t.Errorf("%s: log %v", c.name, app.Log)
		}
		if n := app.Fake.Reads["head_runs"]; n != c.reads {
			t.Errorf("%s: %d runs reads, want %d", c.name, n, c.reads)
		}
	}

	// unknown, and green when read: posts
	app := wftest.New(cfg, "alice")
	pr := pfPR()
	app.DetailItm = pr
	app.Fake.AnyHead = pr.HeadRefOid // the head re-read before the command: unmoved
	app.Confirms = []bool{true}
	app.Fake.FileRuns = map[string][]model.WorkflowRun{"acme/infra:preflight.yml": {pfRun(1, "completed", "success", t0)}}
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)
	w.Approve(app, pr, nil)
	if !eq(posted(app), one(3622, "/approve "+idA)) || app.Fake.Reads["head_runs"] != 1 {
		t.Errorf("unknown then green: posted %v, reads %v", posted(app), app.Fake.Reads)
	}

	// the detail stored a stale "running": read again, it passed since
	app = wftest.New(cfg, "alice")
	pr = pfPR()
	pr.Set(ExtPreflight, Preflight{SHA: pfHead, State: PreflightRunning})
	app.DetailItm = pr
	app.Fake.AnyHead = pr.HeadRefOid // the head re-read before the command: unmoved
	app.Confirms = []bool{true}
	app.Fake.FileRuns = map[string][]model.WorkflowRun{"acme/infra:preflight.yml": {pfRun(1, "completed", "success", t0)}}
	New(cfg.TerraformApprove, cfg.MaintenanceWindow).Approve(app, pr, nil)
	if !eq(posted(app), one(3622, "/approve "+idA)) {
		t.Errorf("stale running, now green: posted %v", posted(app))
	}

	// a known pass on this head (the list row's): no read
	app = wftest.New(cfg, "alice")
	pr = pfPR()
	listed := pfPR()
	listed.Set(ExtPreflight, Preflight{SHA: pfHead, State: PreflightPassed})
	app.DetailItm = pr
	app.Fake.AnyHead = pr.HeadRefOid // the head re-read before the command: unmoved
	app.Confirms = []bool{true}
	w.Approve(app, pr, listed)
	if !eq(posted(app), one(3622, "/approve "+idA)) || app.Fake.Reads["head_runs"] != 0 {
		t.Errorf("known pass: posted %v, reads %v", posted(app), app.Fake.Reads)
	}

	// a pass stored for an older head counts for nothing
	pr = pfPR()
	pr.Set(ExtPreflight, Preflight{SHA: oldSHA, State: PreflightPassed})
	if _, ok := PreflightOf(pr, nil); ok {
		t.Error("an older head's verdict stands for this one")
	}

	// a read that fails posts nothing
	app = wftest.New(cfg, "alice")
	pr = pfPR()
	app.DetailItm = pr
	app.Fake.AnyHead = pr.HeadRefOid // the head re-read before the command: unmoved
	app.Confirms = []bool{true}
	app.Fake.Fail["head_runs"] = &fakeErr{}
	w.Approve(app, pr, nil)
	if len(app.Fake.CommentsPosted) != 0 || !hasLog(app, "notice:", "couldn't read preflight on c0ffee1") {
		t.Errorf("failed read: posted %v, log %v", posted(app), app.Log)
	}

	// off: no read, posts
	off := testCfg()
	app = wftest.New(off, "alice")
	pr = pfPR()
	app.DetailItm = pr
	app.Fake.AnyHead = pr.HeadRefOid // the head re-read before the command: unmoved
	app.Confirms = []bool{true}
	New(off.TerraformApprove, off.MaintenanceWindow).Approve(app, pr, nil)
	if !eq(posted(app), one(3622, "/approve "+idA)) || app.Fake.Reads["head_runs"] != 0 {
		t.Errorf("off: posted %v, reads %v", posted(app), app.Fake.Reads)
	}
}

type fakeErr struct{}

func (*fakeErr) Error() string { return "502 bad gateway" }

// TestApproveRefusesAConflict: with refuse_conflicting, A on a PR that
// conflicts with its base says so and posts nothing; without it, or
// while GitHub still computes, it posts.
func TestApproveRefusesAConflict(t *testing.T) {
	cfg := testCfg()
	cfg.TerraformApprove.RefuseConflicting = true
	pr := simple("prod/07-warehouse", idA, 0)
	pr.Mergeable = "CONFLICTING"
	app, handled := approve(t, cfg, pr, script{confirms: []bool{true}})
	if !handled || len(app.Fake.CommentsPosted) != 0 || len(app.Questions) != 0 ||
		!hasLog(app, "notice:", "#3622 conflicts with main — rebase first; the validator refuses it") {
		t.Errorf("conflict: posted %v, log %v", posted(app), app.Log)
	}
	pr.Mergeable = "UNKNOWN"
	app, _ = approve(t, cfg, pr, script{confirms: []bool{true}})
	if !eq(posted(app), one(3622, "/approve "+idA)) {
		t.Errorf("unknown mergeable: posted %v", posted(app))
	}
	cfg.TerraformApprove.RefuseConflicting = false
	pr.Mergeable = "CONFLICTING"
	app, _ = approve(t, cfg, pr, script{confirms: []bool{true}})
	if !eq(posted(app), one(3622, "/approve "+idA)) {
		t.Errorf("refuse_conflicting off: posted %v", posted(app))
	}
}

// TestPreflightOnTheRow: the refresh reads the preflight workflow's runs
// once per repo with an open PR and puts each listed head's verdict on
// its row; a red or running one is the row's chip, a head the runs do
// not name stays unknown. The detail's own read is the card's line.
func TestPreflightOnTheRow(t *testing.T) {
	t0 := at("2026-10-22T18:00:00Z")
	cfg := testCfg()
	cfg.TerraformApprove.PreflightWorkflow = "preflight.yml"
	w := New(cfg.TerraformApprove, cfg.MaintenanceWindow)

	gh := fake.New("alice")
	other := "beef" + strings.Repeat("0", 36)
	gh.FileRuns = map[string][]model.WorkflowRun{"acme/infra:preflight.yml": {pfRun(1, "completed", "failure", t0)}}
	red := &model.PR{Repo: infra, Number: 1, State: "OPEN", HeadRefOid: pfHead}
	unknown := &model.PR{Repo: infra, Number: 2, State: "OPEN", HeadRefOid: other}
	red2 := &model.PR{Repo: infra, Number: 3, State: "OPEN", HeadRefOid: pfHead}
	prs := []*model.PR{red, unknown, red2}
	st, warns, err := w.Refresh(context.Background(), gh, nil, prs, nil)
	if err != nil || len(warns) != 0 {
		t.Fatalf("refresh: %v %v", err, warns)
	}
	if gh.Reads["head_runs"] != 1 {
		t.Errorf("file runs reads %d, want one per repo", gh.Reads["head_runs"])
	}
	w.Annotate(prs, nil, st)
	if l, st := w.ChipNote(red, nil); l != PreflightFailedLabel || st != "chip.fail" {
		t.Errorf("red row: %q %q", l, st)
	}
	if c := w.Classify(red, nil, "alice", false); c != nil {
		t.Errorf("the preflight note replaced the row's chip: %+v", c)
	}
	if l, _ := w.ChipNote(unknown, nil); l != "" {
		t.Errorf("unknown row: %q", l)
	}

	// the detail: EnrichDetail reads the head's runs; running shows on
	// the card and the header chip
	planRun := model.WorkflowRun{ID: 100, Path: ".github/workflows/plan.yml", HeadSHA: pfHead, Status: "completed", Conclusion: "success", CreatedAt: t0}
	gh.Runs = map[string][]model.WorkflowRun{pfHead: {planRun, pfRun(2, "in_progress", "", t0.Add(time.Minute)), pfRun(1, "completed", "failure", t0)}}
	pr := pfPR()
	w.EnrichDetail(context.Background(), gh, pr, red)
	if l, _ := w.ChipNote(pr, red); l != PreflightRunningLabel {
		t.Errorf("detail chip: %q", l)
	}
	app := wftest.New(cfg, "alice")
	card := ""
	for _, l := range w.DetailCards(app, pr, red, 140) {
		card += text.SegsText(l.Segs) + "\n"
	}
	if !strings.Contains(card, "preflight is still running on c0ffee1") {
		t.Errorf("card:\n%s", card)
	}

	// a repo without the workflow is no warning; another failure is
	gh.Fail["head_runs"] = &ghapi.Error{Status: 404, Message: "Not Found"}
	if _, warns, err := New(cfg.TerraformApprove, nil).Refresh(context.Background(), gh, nil, prs, nil); err != nil || len(warns) != 0 {
		t.Errorf("404: %v %v", err, warns)
	}
	gh.Fail["head_runs"] = &ghapi.Error{Status: 502, Message: "Bad Gateway"}
	if _, warns, err := New(cfg.TerraformApprove, nil).Refresh(context.Background(), gh, nil, prs, nil); err != nil || len(warns) != 1 {
		t.Errorf("502: %v %v", err, warns)
	}

	// off: no read at all
	gh2 := fake.New("alice")
	st, _, _ = New(testCfg().TerraformApprove, nil).Refresh(context.Background(), gh2, nil, prs, nil)
	if st != nil || gh2.Reads["head_runs"] != 0 {
		t.Errorf("off: state %v, reads %v", st, gh2.Reads)
	}
}
