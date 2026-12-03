package failedruns

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/model"
)

func mainFollow() config.FailedRunsFollow {
	return config.FailedRunsFollow{Repo: infra, Workflow: "checks.yml", BranchGlob: "main", LookbackHours: 48}
}

// pushed is a checks run on branch: a push, from the repo itself.
func pushed(id int64, branch, status, conclusion string, age time.Duration) model.WorkflowRun {
	return model.WorkflowRun{ID: id, RunNumber: int(id), Name: "checks", Status: status, Conclusion: conclusion, Event: "push",
		HeadBranch: branch, DisplayTitle: fmt.Sprintf("commit %d", id), Actor: model.Actor{Login: "carol"},
		HeadRepository: model.RunRepo{FullName: "acme/infra"},
		CreatedAt:      t0.Add(-age - time.Minute), UpdatedAt: t0.Add(-age)}
}

// TestExact: a glob with no metacharacter names one branch.
func TestExact(t *testing.T) {
	for glob, want := range map[string]bool{"main": true, "release/2.x": true, "land/*": false, "rel-?": false, `a\*`: false, "": false} {
		if got := Exact(glob); got != want {
			t.Errorf("Exact(%q) = %v, want %v", glob, got, want)
		}
	}
}

// TestALaterPassOnMainClearsTheFailure: on a branch that lives on, only
// the newest run counts. A failure followed by a pass is no row; a pass
// followed by a failure is; a newer run still going hides the failure
// until it ends.
func TestALaterPassOnMainClearsTheFailure(t *testing.T) {
	branches := []string{"main"}
	cases := []struct {
		name string
		runs []model.WorkflowRun
		want string // the row's run number, "" for none
	}{
		{"fixed by a later run", []model.WorkflowRun{pushed(1, "main", "completed", "failure", 3*time.Hour), pushed(2, "main", "completed", "success", time.Hour)}, ""},
		{"broken by a later run", []model.WorkflowRun{pushed(1, "main", "completed", "success", 3*time.Hour), pushed(2, "main", "completed", "failure", time.Hour)}, "#2"},
		{"a later run still going", []model.WorkflowRun{pushed(1, "main", "completed", "failure", 3*time.Hour), pushed(2, "main", "in_progress", "", time.Minute)}, ""},
		{"a later cancel is no fix", []model.WorkflowRun{pushed(1, "main", "completed", "failure", 3*time.Hour), pushed(2, "main", "completed", "cancelled", time.Hour)}, ""},
	}
	for _, c := range cases {
		got := Pick(mainFollow(), c.runs, branches)
		num := ""
		if len(got) == 1 {
			num = got[0].Num()
		}
		if len(got) > 1 || num != c.want {
			t.Errorf("%s: rows %+v, want %q", c.name, got, c.want)
		}
	}
}

// TestAForkRunIsNotTheBranch: a pull request from a fork's own "main"
// is neither a failure on main nor a pass that clears one.
func TestAForkRunIsNotTheBranch(t *testing.T) {
	fork := func(id int64, conclusion string, age time.Duration) model.WorkflowRun {
		r := pushed(id, "main", "completed", conclusion, age)
		r.Event, r.HeadRepository = "pull_request", model.RunRepo{FullName: "mallory/infra"}
		return r
	}
	same := pushed(9, "main", "completed", "failure", 30*time.Minute)
	same.Event = "pull_request" // a PR from the repo's own main still counts
	for name, c := range map[string]struct {
		runs []model.WorkflowRun
		want string
	}{
		"a fork's failure":      {[]model.WorkflowRun{pushed(1, "main", "completed", "success", 3*time.Hour), fork(2, "failure", time.Hour)}, ""},
		"a fork's pass":         {[]model.WorkflowRun{pushed(1, "main", "completed", "failure", 3*time.Hour), fork(2, "success", time.Hour)}, "#1"},
		"the repo's own PR run": {[]model.WorkflowRun{pushed(1, "main", "completed", "success", 3*time.Hour), same}, "#9"},
		"no head repository known": {[]model.WorkflowRun{func() model.WorkflowRun {
			r := fork(3, "failure", time.Hour)
			r.HeadRepository = model.RunRepo{}
			return r
		}()}, "#3"},
	} {
		got := Pick(mainFollow(), c.runs, []string{"main"})
		num := ""
		if len(got) == 1 {
			num = got[0].Num()
		}
		if num != c.want {
			t.Errorf("%s: rows %+v, want %q", name, got, c.want)
		}
	}
}

// TestOneBranchReadsOnlyItsOwnRuns: following one branch of a busy
// workflow reads that branch's runs, one request, however many pull
// request runs came after them. Before, the read paged through every
// branch's runs: three pages, a warning that older runs went unread, and
// main's runs out of reach behind 300 pull request runs.
func TestOneBranchReadsOnlyItsOwnRuns(t *testing.T) {
	w, a, now := setup(t, mainFollow())
	var runs []model.WorkflowRun
	for i := range 320 { // pull request runs, all newer than main's
		r := pushed(int64(100+i), fmt.Sprintf("fix/%d", i), "completed", "failure", time.Duration(i)*time.Minute)
		r.Event = "pull_request"
		runs = append(runs, r)
	}
	runs = append(runs, pushed(1, "main", "completed", "success", 10*time.Hour), pushed(2, "main", "completed", "failure", 8*time.Hour))
	a.Fake.FileRuns = map[string][]model.WorkflowRun{"acme/infra:checks.yml": runs}
	st, warns, err := refresh(t, w, a)
	if err != nil || len(warns) != 0 {
		t.Fatalf("err %v warnings %v", err, warns)
	}
	if len(st.Items) != 1 || st.Items[0].Branch != "main" || st.Items[0].Num() != "#2" {
		t.Fatalf("items = %+v", st.Items)
	}
	if n, h := a.Fake.Reads["branch_runs"], a.Fake.Reads["head_runs"]; n != 1 || h != 0 {
		t.Errorf("reads: branch_runs %d head_runs %d, want 1 and 0", n, h)
	}
	// a later pass on main clears the row at the next read
	a.Fake.FileRuns["acme/infra:checks.yml"] = append(runs, pushed(3, "main", "completed", "success", time.Minute))
	*now = now.Add(5 * time.Minute)
	st, _, _ = refresh(t, w, a)
	if len(st.Items) != 0 {
		t.Errorf("items after a later pass = %+v", st.Items)
	}
	if rows := w.Sections(a, nil, "alice"); rows != nil {
		t.Errorf("rows after a later pass: %+v", rows)
	}
}

// TestOneBranchKeepsTheLookback: a failure older than lookback_hours is
// not read, as for a glob.
func TestOneBranchKeepsTheLookback(t *testing.T) {
	w, a, _ := setup(t, mainFollow())
	a.Fake.FileRuns = map[string][]model.WorkflowRun{"acme/infra:checks.yml": {pushed(1, "main", "completed", "failure", 49*time.Hour)}}
	st, _, _ := refresh(t, w, a)
	if len(st.Items) != 0 {
		t.Errorf("items = %+v", st.Items)
	}
	if !strings.Contains(w.HelpRows()[0][1], "no newer run") {
		t.Error("help row")
	}
}
