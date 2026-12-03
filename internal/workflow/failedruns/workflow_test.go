package failedruns

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

var (
	infra = model.Repo{Owner: "acme", Name: "infra"}
	t0    = time.Date(2026, 11, 20, 15, 0, 0, 0, time.UTC)
)

func follow() config.FailedRunsFollow {
	return config.FailedRunsFollow{Repo: infra, Workflow: "lander.yml", BranchGlob: "land/*", LookbackHours: 48}
}

// dispatched is a lander run: it runs on main (a dispatch) and names the
// branch it lands in its title.
func dispatched(id int64, branch, status, conclusion string, age time.Duration) model.WorkflowRun {
	return model.WorkflowRun{ID: id, Name: "lander", Status: status, Conclusion: conclusion, Event: "repository_dispatch",
		HeadBranch: "main", DisplayTitle: "land `" + branch + "`", Actor: model.Actor{Login: "bob"},
		HTMLURL: "https://github.com/acme/infra/actions/runs/1", CreatedAt: t0.Add(-age - time.Minute), UpdatedAt: t0.Add(-age)}
}

func TestGlobPrefix(t *testing.T) {
	for glob, want := range map[string]string{"land/*": "land/", "fix-?": "fix-", "rel/[0-9]*": "rel/", "exact": "exact", "*": "", `a\*`: "a"} {
		if got := GlobPrefix(glob); got != want {
			t.Errorf("GlobPrefix(%q) = %q, want %q", glob, got, want)
		}
	}
}

// TestRunBranch: a run's own branch wins when it matches; a dispatched
// run (on main) is matched by a word of its title, quotes stripped.
func TestRunBranch(t *testing.T) {
	own := model.WorkflowRun{HeadBranch: "land/a", DisplayTitle: "land land/b"}
	if got := RunBranch(own, "land/*"); got != "land/a" {
		t.Errorf("own branch: %q", got)
	}
	for title, want := range map[string]string{
		"land land/x":          "land/x",
		"land `land/x`":        "land/x",
		`land "land/x": typo`:  "land/x",
		"(land/x)":             "land/x",
		"land the docs":        "",
		"land land/x/y deeper": "", // * does not cross a slash
	} {
		r := model.WorkflowRun{HeadBranch: "main", DisplayTitle: title, Event: "repository_dispatch"}
		if got := RunBranch(r, "land/*"); got != want {
			t.Errorf("RunBranch(%q) = %q, want %q", title, got, want)
		}
	}
}

// TestPick: one row per branch, from its newest run, only when that run
// completed and failed and the branch still exists.
func TestPick(t *testing.T) {
	runs := []model.WorkflowRun{
		dispatched(1, "land/a", "completed", "failure", time.Hour),            // newest on a: a row
		dispatched(2, "land/a", "completed", "success", 2*time.Hour),          // older on a: ignored
		dispatched(3, "land/b", "completed", "success", 30*time.Minute),       // b passed after failing
		dispatched(4, "land/b", "completed", "failure", 3*time.Hour),          //
		dispatched(5, "land/c", "completed", "failure", 4*time.Hour),          // c's branch is gone: resolved
		dispatched(6, "land/d", "in_progress", "", 5*time.Minute),             // d being retried
		dispatched(7, "land/d", "completed", "failure", 2*time.Hour),          //
		dispatched(8, "land/e", "completed", "cancelled", 10*time.Minute),     // a cancel is not a failure
		dispatched(9, "land/f", "completed", "timed_out", 20*time.Minute),     // a timeout is
		dispatched(10, "other/g", "completed", "failure", 20*time.Minute),     // outside the glob
		dispatched(11, "land/h", "completed", "startup_failure", time.Minute), // a broken workflow file is
	}
	got := Pick(follow(), runs, []string{"land/a", "land/b", "land/d", "land/e", "land/f", "land/h", "other/g"})
	var names []string
	for _, it := range got {
		names = append(names, it.Branch+"="+it.Conclusion())
	}
	if want := "land/h=startup failure,land/f=timed out,land/a=failure"; strings.Join(names, ",") != want {
		t.Errorf("Pick = %v, want %s", names, want)
	}
}

func setup(t *testing.T, follows ...config.FailedRunsFollow) (*Workflow, *wftest.App, *time.Time) {
	t.Helper()
	now := t0
	old := clock.Now
	clock.Now = func() time.Time { return now }
	t.Cleanup(func() { clock.Now = old })
	if len(follows) == 0 {
		follows = []config.FailedRunsFollow{follow()}
	}
	cfg := config.Default()
	cfg.Reviews.Repos = []model.Repo{infra}
	fr := config.DefaultFailedRuns()
	fr.Follow = follows
	cfg.FailedRuns = fr
	a := wftest.New(cfg, "alice", infra)
	a.ViewName = "list"
	a.Fake.FileRuns = map[string][]model.WorkflowRun{
		"acme/infra:lander.yml": {
			dispatched(1, "land/a", "completed", "failure", time.Hour),
			dispatched(2, "land/b", "completed", "success", time.Hour),
		},
	}
	a.Fake.Branches = map[model.Repo][]string{infra: {"land/a", "land/b", "main"}}
	return New(fr), a, &now
}

func refresh(t *testing.T, w *Workflow, a *wftest.App) (*State, []string, error) {
	t.Helper()
	st, warns, err := w.Refresh(context.Background(), a.Fake, nil, nil, nil)
	if st != nil {
		w.Apply(a, st)
	}
	s, _ := st.(*State)
	return s, warns, err
}

// TestAFailedRunIsARowAndYours: the failed run on a live branch is a row,
// the viewer's turn, with o opening the run; the header counts it.
func TestAFailedRunIsARowAndYours(t *testing.T) {
	w, a, _ := setup(t)
	if _, _, err := refresh(t, w, a); err != nil {
		t.Fatal(err)
	}
	rows := w.Sections(a, nil, "alice")
	if len(rows) != 2 || rows[0].Item != "failed runs (1)" {
		t.Fatalf("sections = %+v", rows)
	}
	rk := w.RowKinds()[RowFailed]
	r := rows[1]
	turn := rk.Turn(a, r)
	if turn.Kind != workflow.TurnYou || turn.Key != "o" || turn.What != "infra land/a" {
		t.Errorf("turn = %+v", turn)
	}
	if u := rk.URL(a, r); u != "https://github.com/acme/infra/actions/runs/1" {
		t.Errorf("url = %q", u)
	}
	if rk.Browse != "run" {
		t.Errorf("browse = %q", rk.Browse)
	}
	L := rk.Layout(a, []workflow.Row{r}, 140, 12, 10)
	line := text.SegsText(rk.Segs(a, r, L, 140, 0))
	for _, want := range []string{"land/a", "failure", "lander", "bob", "land `land/a`"} {
		if !strings.Contains(line, want) {
			t.Errorf("row %q lacks %q", line, want)
		}
	}
	if s := text.SegsText(w.SummarySegs(a)); !strings.Contains(s, "1 failed run") {
		t.Errorf("summary = %q", s)
	}
	if w.SearchText(r) == "" || !strings.Contains(w.SearchText(r), "land/a") {
		t.Errorf("search = %q", w.SearchText(r))
	}
}

// TestDeletingTheBranchResolvesTheRow: once the branch is gone the next
// read (after every_secs, never before) drops the row.
func TestDeletingTheBranchResolvesTheRow(t *testing.T) {
	w, a, now := setup(t)
	refresh(t, w, a)
	a.Fake.Branches[infra] = []string{"main"}
	*now = now.Add(time.Minute)
	refresh(t, w, a)
	if len(w.Sections(a, nil, "alice")) != 2 {
		t.Fatal("re-read before every_secs")
	}
	if n := a.Fake.Reads["head_runs"]; n != 1 {
		t.Errorf("head_runs reads = %d, want 1", n)
	}
	*now = now.Add(5 * time.Minute)
	refresh(t, w, a)
	if rows := w.Sections(a, nil, "alice"); rows != nil {
		t.Errorf("rows after the branch went: %+v", rows)
	}
	if w.SummarySegs(a) != nil {
		t.Error("summary with no rows")
	}
}

// TestOneBranchReadPerPrefix: two entries in one repo under one prefix
// share a branch read.
func TestOneBranchReadPerPrefix(t *testing.T) {
	f2 := follow()
	f2.Workflow = "other.yml"
	w, a, _ := setup(t, follow(), f2)
	refresh(t, w, a)
	if n := a.Fake.Reads["branch_refs"]; n != 1 {
		t.Errorf("branch_refs reads = %d, want 1", n)
	}
	if n := a.Fake.Reads["head_runs"]; n != 2 {
		t.Errorf("head_runs reads = %d, want 2", n)
	}
}

// TestAFailedReadKeepsTheLastRows: a read that fails keeps the entry's
// rows and warns, naming the permission on a 403; a rate limit hands back
// the last state with the error.
func TestAFailedReadKeepsTheLastRows(t *testing.T) {
	w, a, now := setup(t)
	refresh(t, w, a)
	a.Fake.Fail = map[string]error{"branch_refs": &ghapi.Error{Status: 403, Message: "Resource not accessible"}}
	*now = now.Add(10 * time.Minute)
	st, warns, err := refresh(t, w, a)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Items) != 1 || st.Items[0].Branch != "land/a" {
		t.Errorf("items = %+v", st.Items)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "Contents: Read") {
		t.Errorf("warnings = %v", warns)
	}
	a.Fake.Fail = map[string]error{"head_runs": &ghapi.Error{Status: 403, RetryAt: t0.Add(time.Hour)}}
	*now = now.Add(10 * time.Minute)
	st2, _, err := w.Refresh(context.Background(), a.Fake, nil, nil, nil)
	if !ghapi.IsRateLimit(err) {
		t.Fatalf("err = %v, want a rate limit", err)
	}
	if st2.(*State) != st {
		t.Error("a rate limit did not hand back the last state")
	}
	a.Fake.Fail = map[string]error{"head_runs": errors.New("boom")}
	*now = now.Add(10 * time.Minute)
	st3, warns, _ := refresh(t, w, a)
	if len(st3.Items) != 1 || len(warns) != 1 || !strings.Contains(warns[0], "boom") {
		t.Errorf("plain error: %+v %v", st3.Items, warns)
	}
}

// TestPagesWhileInsideTheLookback: a full page that ends inside the
// lookback reads the next one, up to maxPages, and warns when even those
// end inside it; a page that reaches past the lookback stops the reading
// and the runs older than it are dropped.
func TestPagesWhileInsideTheLookback(t *testing.T) {
	w, a, now := setup(t)
	busy := func(n int, every time.Duration) []model.WorkflowRun {
		var runs []model.WorkflowRun
		for i := range n {
			runs = append(runs, dispatched(int64(100+i), "land/z", "completed", "success", time.Duration(i)*every))
		}
		return runs
	}
	// 320 runs a minute apart, land/a's failure among them on page 2: all
	// inside 48h, so three full pages and a warning
	runs := busy(320, time.Minute)
	runs[150] = dispatched(1, "land/a", "completed", "failure", 150*time.Minute)
	a.Fake.FileRuns["acme/infra:lander.yml"] = runs
	st, warns, _ := refresh(t, w, a)
	if n := a.Fake.Reads["head_runs"]; n != 3 {
		t.Errorf("pages read = %d, want 3", n)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "only the newest 300 read") {
		t.Errorf("warnings = %v", warns)
	}
	if len(st.Items) != 1 || st.Items[0].Branch != "land/a" {
		t.Errorf("items = %+v", st.Items)
	}
	// 150 runs an hour apart: page 1 ends 99h back, past the 48h lookback:
	// one page, no warning, and the old failure on land/a is outside it
	a.Fake.Reads = nil
	a.Fake.FileRuns["acme/infra:lander.yml"] = append(busy(150, time.Hour), dispatched(1, "land/a", "completed", "failure", 60*time.Hour))
	*now = now.Add(10 * time.Minute)
	st, warns, _ = refresh(t, w, a)
	if n := a.Fake.Reads["head_runs"]; n != 1 || len(warns) != 0 || len(st.Items) != 0 {
		t.Errorf("reads %d, warnings %v, items %+v", n, warns, st.Items)
	}
}

// TestOverlappingEntriesListABranchOnce: two entries whose globs both
// match a branch list it once.
func TestOverlappingEntriesListABranchOnce(t *testing.T) {
	f2 := follow()
	f2.BranchGlob = "land/a*"
	w, a, _ := setup(t, follow(), f2)
	st, _, _ := refresh(t, w, a)
	if len(st.Items) != 1 {
		t.Errorf("items = %+v", st.Items)
	}
}

// TestAPushRunsTitleIsNeverRead: a push run on main whose commit headline
// names a followed branch does not belong to it.
func TestAPushRunsTitleIsNeverRead(t *testing.T) {
	r := dispatched(1, "land/a", "completed", "failure", time.Hour)
	r.Event = "push"
	if b := RunBranch(r, "land/*"); b != "" {
		t.Errorf("push run's branch = %q", b)
	}
}

// TestURLStaysOnHost: a run link on another host is never opened; the
// run's page is built from its id instead.
func TestURLStaysOnHost(t *testing.T) {
	_, a, _ := setup(t)
	it := &Item{Repo: infra, Workflow: "lander.yml", Branch: "land/a", Run: model.WorkflowRun{ID: 42, HTMLURL: "https://evil.example.com/x"}}
	if u := URL(a, it); u != "https://github.com/acme/infra/actions/runs/42" {
		t.Errorf("url = %q", u)
	}
}
