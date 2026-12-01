package deployments

import (
	"context"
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
	app0 = model.Repo{Owner: "acme", Name: "app"}
	t0   = time.Date(2026, 11, 20, 15, 0, 0, 0, time.UTC)
)

// setup follows acme/app's beta and release: beta's newest status is an
// hour old, release's three days (a review environment stuck waiting).
func setup(t *testing.T) (*Workflow, *wftest.App, *time.Time) {
	t.Helper()
	now := t0
	old := clock.Now
	clock.Now = func() time.Time { return now }
	t.Cleanup(func() { clock.Now = old })
	cfg := config.Default()
	cfg.Reviews.Repos = []model.Repo{app0}
	dp := config.DefaultDeployments()
	dp.Follow = []config.DeploymentFollow{{Repo: app0, Environments: []string{"beta", "release"}}}
	cfg.Deployments = dp
	a := wftest.New(cfg, "alice", app0)
	a.ViewName = "list"
	a.Fake.Deploys = map[string][]model.Deployment{
		"acme/app@beta":    {{ID: 11, Ref: "main", SHA: "3f888d2aa", Creator: model.Actor{Login: "infra-bot"}, CreatedAt: now.Add(-2 * time.Hour)}},
		"acme/app@release": {{ID: 12, Ref: "v2.4.0", SHA: "9b1e4a7cc", Creator: model.Actor{Login: "bob"}, CreatedAt: now.Add(-80 * time.Hour)}},
	}
	a.Fake.DeployStatuses = map[int64][]model.DeploymentStatus{
		11: {{State: "success", Description: "deployed to beta", CreatedAt: now.Add(-time.Hour)}},
		12: {{State: "waiting", Description: "waiting for store review", LogURL: "https://github.com/acme/app/actions/runs/12", CreatedAt: now.Add(-72 * time.Hour)}},
	}
	return New(dp), a, &now
}

func refresh(t *testing.T, w *Workflow, a *wftest.App) *State {
	t.Helper()
	st, _, err := w.Refresh(context.Background(), a.Fake, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Apply(a, st)
	return st.(*State)
}

func row(t *testing.T, w *Workflow, a *wftest.App, env string) (workflow.Row, string) {
	t.Helper()
	for _, r := range w.Sections(a, nil, "alice") {
		if it, ok := r.Item.(*Item); ok && it.Env == env {
			rk := w.RowKinds()[RowDeploy]
			L := rk.Layout(a, []workflow.Row{r}, 140, 10, 10)
			return r, text.SegsText(rk.Segs(a, r, L, 140, 0))
		}
	}
	t.Fatalf("no row for %s", env)
	return workflow.Row{}, ""
}

// TestAStaleDeploymentIsFlaggedAndYours: a deployment whose newest status
// is three days old (stale_after_hours 48) is flagged "stale · 3d" and is
// the viewer's turn, with o opening its log; a fresh one is nobody's.
func TestAStaleDeploymentIsFlaggedAndYours(t *testing.T) {
	w, a, _ := setup(t)
	refresh(t, w, a)
	rows := w.Sections(a, nil, "alice")
	if len(rows) != 3 || rows[0].Item != "deployments (2)" {
		t.Fatalf("sections = %+v", rows)
	}
	rk := w.RowKinds()[RowDeploy]

	r, line := row(t, w, a, "release")
	for _, want := range []string{"release", "stale · 3d", "v2.4.0 @9b1e4a7", "bob", "waiting for store review"} {
		if !strings.Contains(line, want) {
			t.Errorf("release row lacks %q: %q", want, line)
		}
	}
	turn := rk.Turn(a, r)
	if turn.Kind != workflow.TurnYou || turn.Key != "o" || turn.Noun != "deployment" {
		t.Errorf("stale turn = %+v", turn)
	}
	if u := rk.URL(a, r); u != "https://github.com/acme/app/actions/runs/12" {
		t.Errorf("URL = %q, want the status's log", u)
	}

	r, line = row(t, w, a, "beta")
	if !strings.Contains(line, "success") || strings.Contains(line, "stale") || !strings.Contains(line, "deployed to beta") {
		t.Errorf("beta row: %q", line)
	}
	if turn := rk.Turn(a, r); turn.Kind != workflow.TurnNone {
		t.Errorf("a fresh deployment is nobody's turn: %+v", turn)
	}
	if u := rk.URL(a, r); u != "https://github.com/acme/app/deployments/beta" {
		t.Errorf("URL without a status link = %q", u)
	}
	if s := text.SegsText(w.SummarySegs(a)); !strings.Contains(s, "1 stale deployment") {
		t.Errorf("summary = %q", s)
	}
}

// TestNoTimeoutButAFreshStatusClearsTheFlag: the row stays for days with
// no timeout; a deployment that finished is never stale, however quiet
// its environment; a new status clears the flag at the next read.
func TestNoTimeoutButAFreshStatusClearsTheFlag(t *testing.T) {
	w, a, now := setup(t)
	refresh(t, w, a)
	*now = now.Add(30 * 24 * time.Hour)
	refresh(t, w, a)
	if r, line := row(t, w, a, "beta"); strings.Contains(line, "stale") || !strings.Contains(line, "success") || w.RowKinds()[RowDeploy].Turn(a, r).Kind != workflow.TurnNone {
		t.Errorf("a successful deployment 30 days old is listed, not stale and nobody's turn: %q", line)
	}
	if _, line := row(t, w, a, "release"); !strings.Contains(line, "stale · 33d") {
		t.Errorf("the waiting release is still stale after 30 days: %q", line)
	}
	a.Fake.Mutate(func() {
		a.Fake.DeployStatuses[12] = []model.DeploymentStatus{{State: "success", Description: "released", CreatedAt: *now}}
	})
	*now = now.Add(16 * time.Minute)
	refresh(t, w, a)
	if r, line := row(t, w, a, "release"); strings.Contains(line, "stale") || w.RowKinds()[RowDeploy].Turn(a, r).Kind != workflow.TurnNone {
		t.Errorf("a fresh status clears the flag: %q", line)
	}
}

// TestTwoReadsPerEnvironmentAndNoneBetween: a read costs one deployments
// call and one statuses call per followed environment; a refresh before
// every_secs has passed makes none and keeps the last state.
func TestTwoReadsPerEnvironmentAndNoneBetween(t *testing.T) {
	w, a, now := setup(t)
	refresh(t, w, a)
	if d, s := a.Fake.Reads["deployments"], a.Fake.Reads["deployment_statuses"]; d != 2 || s != 2 {
		t.Fatalf("first read: %d deployments, %d statuses calls, want 2 and 2", d, s)
	}
	*now = now.Add(14 * time.Minute) // every_secs is 900
	st := refresh(t, w, a)
	if d, s := a.Fake.Reads["deployments"], a.Fake.Reads["deployment_statuses"]; d != 2 || s != 2 {
		t.Errorf("a refresh within every_secs read again: %d, %d", d, s)
	}
	if len(st.Items) != 2 || st.Items[1].Status == nil {
		t.Errorf("the last state is handed back: %+v", st.Items)
	}
	*now = now.Add(2 * time.Minute)
	refresh(t, w, a)
	if d, s := a.Fake.Reads["deployments"], a.Fake.Reads["deployment_statuses"]; d != 4 || s != 4 {
		t.Errorf("after every_secs: %d, %d, want 4 and 4", d, s)
	}

	// an environment with no deployment costs one call, not two
	a.Fake.Mutate(func() { delete(a.Fake.Deploys, "acme/app@beta") })
	*now = now.Add(time.Hour)
	refresh(t, w, a)
	if d, s := a.Fake.Reads["deployments"], a.Fake.Reads["deployment_statuses"]; d != 6 || s != 5 {
		t.Errorf("no deployment: %d, %d, want 6 and 5", d, s)
	}
	if _, line := row(t, w, a, "beta"); !strings.Contains(line, "no deployment to beta yet") {
		t.Errorf("empty environment row: %q", line)
	}
}

// TestAFailedReadKeepsTheLastDeployment: a read that fails keeps the
// environment's last deployment on its row with the reason, and warns; a
// rate limit hands back the last state.
func TestAFailedReadKeepsTheLastDeployment(t *testing.T) {
	w, a, now := setup(t)
	refresh(t, w, a)
	a.Fake.DeployFail = map[model.Repo]error{app0: &ghapi.Error{Status: 403, Message: "Resource not accessible by personal access token"}}
	*now = now.Add(time.Hour)
	st, warns, err := w.Refresh(context.Background(), a.Fake, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := st.(*State)
	if s.Items[1].Deploy == nil || s.Items[1].Deploy.ID != 12 || s.Items[1].Err == "" {
		t.Errorf("the last deployment stays with the reason: %+v", s.Items[1])
	}
	if len(warns) != 2 || !strings.Contains(warns[0], "Deployments: Read on app") {
		t.Errorf("warnings = %v", warns)
	}
	w.Apply(a, st)
	if _, line := row(t, w, a, "release"); !strings.Contains(line, "couldn't read") {
		t.Errorf("row: %q", line)
	}

	a.Fake.DeployFail = nil
	a.Fake.Fail["deployments"] = &ghapi.Error{Status: 403, Message: "API rate limit exceeded", RetryAt: t0.Add(time.Hour)}
	*now = now.Add(time.Hour)
	st2, _, err := w.Refresh(context.Background(), a.Fake, nil, nil, nil)
	if !ghapi.IsRateLimit(err) || st2.(*State) != s {
		t.Errorf("a rate limit returns the last state: %v %p %p", err, st2, s)
	}
}

func TestIdentNeverMeetsANumber(t *testing.T) {
	a := (&Item{Repo: app0, Env: "beta"}).Ident()
	b := (&Item{Repo: app0, Env: "Beta"}).Ident()
	c := (&Item{Repo: app0, Env: "release"}).Ident()
	if a != b || a == c || a.Number >= 0 || c.Number >= 0 {
		t.Errorf("idents %v %v %v", a, b, c)
	}
}
