package workflow_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

const approvers = "acme/release-approvers"

// eventually polls cond until it holds or a deadline passes.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("never: %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func teamReads(app *wftest.App) int {
	var n int
	app.Fake.Mutate(func() { n = app.Fake.Reads["team_member"] })
	return n
}

// PersonGuard refuses a bot login and nothing else: approvers_team is
// never a gate on the steps below production.
func TestPersonGuard(t *testing.T) {
	app := guardApp(t, "bob", approvers) // bob is not an approver
	if !workflow.PersonGuard(app, "the promotion PR") || len(app.Log) != 0 || teamReads(app) != 0 {
		t.Errorf("a person who is not an approver may: %q, %d team reads", app.Log, teamReads(app))
	}
	app = guardApp(t, "github-actions[bot]", "")
	if workflow.PersonGuard(app, "the go tag") {
		t.Fatal("a bot login is refused")
	}
	if got := lastLog(app); !strings.Contains(got, "notice: the go tag not made: github-actions[bot] is a bot login, and dillodash acts only as a person") {
		t.Errorf("refusal %q", got)
	}
}

// WriteRefused names a repo outside allowed_repos before any prompt.
func TestWriteRefused(t *testing.T) {
	cfg := config.Default()
	app := wftest.New(cfg, "alice")
	portal := model.Repo{Owner: "acme", Name: "web-portal"}
	if workflow.WriteRefused(app, portal, "approve") {
		t.Error("no allowed_repos: every repo is open")
	}
	cfg.GitHub.AllowedRepos = []model.Repo{{Owner: "acme", Name: "infra"}}
	if workflow.WriteRefused(app, model.Repo{Owner: "acme", Name: "infra"}, "approve") {
		t.Error("a listed repo is open")
	}
	if !workflow.WriteRefused(app, portal, "/release-now") {
		t.Fatal("a repo outside the list is refused")
	}
	if got := lastLog(app); got != "notice: /release-now refused: acme/web-portal is not in [github] allowed_repos — this dashboard is read-only there" {
		t.Errorf("notice %q", got)
	}
}

// WarmMembership reads the team in the background so the guard after a
// confirm finds the answer: one read in all.
func TestWarmMembershipPrimesTheGuard(t *testing.T) {
	app := guardApp(t, "alice", approvers)
	workflow.WarmMembership(app)
	eventually(t, "the warm read is remembered", func() bool { return workflow.MemberCached(approvers, "alice") })
	workflow.WarmMembership(app) // remembered: no second read
	if !workflow.PostGuard(app, "/release-now") {
		t.Errorf("alice is an approver: %q", app.Log)
	}
	if n := teamReads(app); n != 1 {
		t.Errorf("team reads = %d, want 1", n)
	}
}

// Nothing to warm with no team or as a bot; a failed read is not
// remembered, so the guard reads again and says why if it fails again.
func TestWarmMembershipSkipsAndForgetsFailures(t *testing.T) {
	for _, c := range []struct{ user, team string }{{"alice", ""}, {"github-actions[bot]", approvers}} {
		app := guardApp(t, c.user, c.team)
		workflow.WarmMembership(app)
		if n := teamReads(app); n != 0 {
			t.Errorf("%s/%q: %d team reads", c.user, c.team, n)
		}
	}
	workflow.WarmMembership(wftest.New(nil, "alice")) // no config: nothing to do

	app := guardApp(t, "alice", approvers)
	app.Fake.Mutate(func() { app.Fake.Fail["team_member"] = errors.New("502 bad gateway") })
	workflow.WarmMembership(app)
	eventually(t, "the warm read went out", func() bool { return teamReads(app) == 1 })
	app.Fake.Mutate(func() { delete(app.Fake.Fail, "team_member") })
	if !workflow.PostGuard(app, "/release-now") {
		t.Errorf("the guard read again: %q", app.Log)
	}
	if n := teamReads(app); n != 2 {
		t.Errorf("team reads = %d, want 2 (the failure was not remembered)", n)
	}
}

// HeadStillForCommand reads the head after the answer, never a primed
// read, and refuses whatever it cannot vouch for: an unloaded head, a
// failed read, a move, a PR no longer open.
func TestHeadStillForCommand(t *testing.T) {
	id := model.Ident{Repo: postRepo, Number: 7}
	shown := &model.PR{Repo: postRepo, Number: 7, HeadRefOid: "aaaaaaa1"}
	app := wftest.New(config.Default(), "alice")
	app.PrimeHeads = true
	app.Fake.PRs = map[model.Ident]*model.PR{id: {Repo: postRepo, Number: 7, HeadRefOid: "aaaaaaa1", State: "OPEN"}}

	if !workflow.HeadStillForCommand(app, nil, "/release-now") {
		t.Error("nothing to check")
	}
	if !workflow.HeadStillForCommand(app, shown, "/release-now") {
		t.Errorf("the same open head: %q", app.Log)
	}

	// primed on the old head, then pushed: the command reads again
	workflow.PrimeHead(app, shown)
	app.Fake.Mutate(func() { app.Fake.PRs[id].HeadRefOid = "bbbbbbb2" })
	refreshes := len(app.Refreshes)
	if workflow.HeadStillForCommand(app, shown, "/release-now") {
		t.Fatal("a primed read stood in for the command's own")
	}
	if got := lastLog(app); !strings.Contains(got, "/release-now not posted: infra#7 moved from aaaaaaa to bbbbbbb") || len(app.Refreshes) != refreshes+1 {
		t.Errorf("moved: %q, refreshes %d", got, len(app.Refreshes))
	}

	app.Fake.Mutate(func() { app.Fake.PRs[id].HeadRefOid, app.Fake.PRs[id].State = "aaaaaaa1", "MERGED" })
	if workflow.HeadStillForCommand(app, shown, "/release-now") || !strings.Contains(lastLog(app), "infra#7 is merged now") {
		t.Errorf("merged: %q", lastLog(app))
	}

	if workflow.HeadStillForCommand(app, &model.PR{Repo: postRepo, Number: 7}, "/release-now") ||
		!strings.Contains(lastLog(app), "infra#7's head isn't loaded") {
		t.Errorf("no head: %q", lastLog(app))
	}

	app.Fake.Mutate(func() { delete(app.Fake.PRs, id) })
	if workflow.HeadStillForCommand(app, shown, "/release-now") || !strings.Contains(lastLog(app), "couldn't re-read infra#7's head (#7 is not a pull request in acme/infra)") {
		t.Errorf("failed read: %q", lastLog(app))
	}
	app.Fake.Mutate(func() { app.Fake.HeadReads = map[model.Ident]string{id: ""} })
	if workflow.HeadStillForCommand(app, shown, "/release-now") || !strings.Contains(lastLog(app), "(no head came back)") {
		t.Errorf("empty head: %q", lastLog(app))
	}
}

// PostFailed says NOT posted when the post surely did not land, and
// "may have posted" with a refresh when nobody can tell.
func TestPostFailed(t *testing.T) {
	app := wftest.New(config.Default(), "alice")
	workflow.PostFailed(app, "release: ", "/release-now", false, errors.New("422 locked"))
	if got := lastLog(app); got != "fail: release: /release-now NOT posted: 422 locked" || len(app.Refreshes) != 0 {
		t.Errorf("sure: %q", got)
	}
	workflow.PostFailed(app, "", "/approve x", true, errors.New("timed out"))
	if got := lastLog(app); got != "fail: /approve x may have posted (timed out) — refreshing; check the thread before posting it again" || len(app.Refreshes) != 1 {
		t.Errorf("unsure: %q, refreshes %v", got, app.Refreshes)
	}
}

// The status line while a post goes out names its first word, never
// the whole body.
func TestPostSaysWhatGoesOut(t *testing.T) {
	app := wftest.New(config.Default(), "alice")
	for body, want := range map[string]string{
		"/approve set-1 --outside-window=\"long reason\"": "flash: posting /approve on infra#7...",
		"   \n ": "flash: posting a comment on infra#7...",
	} {
		app.Log = nil
		if _, _, err := workflow.Post(app, postRepo, 7, body); err != nil {
			t.Fatal(err)
		}
		if len(app.Log) == 0 || app.Log[0] != want {
			t.Errorf("%q: %q", body, app.Log)
		}
	}
}
