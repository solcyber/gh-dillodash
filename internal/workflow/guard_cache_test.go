package workflow_test

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestPostGuardRateLimitIsNotRemembered: a rate-limited team read is an
// error for that post, not the session's answer: the next post reads the
// team again.
func TestPostGuardRateLimitIsNotRemembered(t *testing.T) {
	app := guardApp(t, "alice", "acme/release-approvers")
	app.Fake.Fail["team_member"] = &ghapi.Error{Status: 403, Message: "secondary rate limit", RetryAt: time.Now().Add(time.Minute)}
	workflow.PostGuard(app, "/release-now")
	delete(app.Fake.Fail, "team_member")
	if !workflow.PostGuard(app, "/release-now") {
		t.Fatalf("the member posts once the limit passes: %q", app.Log)
	}
	if n := app.Fake.Reads["team_member"]; n != 2 {
		t.Errorf("read again after the rate limit: %d reads", n)
	}
}

// TestPostGuardNotAMemberExpires: someone added to the team mid-session
// is let through without a restart once the "not a member" answer ages.
func TestPostGuardNotAMemberExpires(t *testing.T) {
	now := time.Date(2026, 3, 4, 15, 0, 0, 0, time.UTC)
	prev := clock.Now
	clock.Now = func() time.Time { return now }
	t.Cleanup(func() { clock.Now = prev })
	app := guardApp(t, "bob", "acme/release-approvers")
	if workflow.PostGuard(app, "/release-now") {
		t.Fatal("not a member yet")
	}
	app.Fake.Teams["acme/release-approvers"] = append(app.Fake.Teams["acme/release-approvers"], "bob")
	if workflow.PostGuard(app, "/release-now") {
		t.Fatal("the answer stands for a while")
	}
	now = now.Add(11 * time.Minute)
	if !workflow.PostGuard(app, "/release-now") {
		t.Errorf("added to the team: posts after the answer ages: %q", app.Log)
	}
}
