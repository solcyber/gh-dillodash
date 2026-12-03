package deploys

import (
	"context"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestSettledForOutlastsTheRefresh: a settled deploy is trusted past
// the refresh interval (a minute over it), never less than two minutes.
func TestSettledForOutlastsTheRefresh(t *testing.T) {
	if got := SettledFor(5 * time.Minute); got != 6*time.Minute {
		t.Errorf("SettledFor(5m) = %v", got)
	}
	if got := SettledFor(30 * time.Second); got != 2*time.Minute {
		t.Errorf("SettledFor(30s) = %v", got)
	}
}

// TestCacheKeysByRepoAndKeepsSettled: a settled deploy is read again
// only after SettledFor; one sha in another repo is its own read; Prune
// keeps the commits in view, Reset none.
func TestCacheKeysByRepoAndKeepsSettled(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	gh := fake.New("alice")
	gh.Runs = map[string][]model.WorkflowRun{"m1": {run(1, "deploy", "completed", "success", time.Hour, now)}}
	c := &Cache{SettledFor: SettledFor(5 * time.Minute)}
	other := model.Repo{Owner: "acme", Name: "api"}
	fetch := func(repo model.Repo, at time.Time) {
		t.Helper()
		if st, err := c.Fetch(context.Background(), gh, repo, "m1", false, at); err != nil || st.Phase != "done" {
			t.Fatalf("fetch: %+v %v", st, err)
		}
	}
	fetch(webPortal, now)
	fetch(webPortal, now.Add(5*time.Minute+10*time.Second)) // the next refresh
	if n := gh.Reads["workflow_runs"]; n != 1 {
		t.Errorf("a settled deploy read again within SettledFor: %d reads", n)
	}
	fetch(other, now)
	if n := gh.Reads["workflow_runs"]; n != 2 {
		t.Errorf("the same sha in another repo: %d reads, want 2", n)
	}
	fetch(webPortal, now.Add(6*time.Minute+time.Second))
	if n := gh.Reads["workflow_runs"]; n != 3 {
		t.Errorf("past SettledFor: %d reads, want 3", n)
	}
	c.Prune(map[string]bool{Key(other, "m1"): true})
	if c.Len() != 1 {
		t.Errorf("after Prune: %d commits", c.Len())
	}
	c.Forget(other, "m1")
	if c.Len() != 0 {
		t.Errorf("after Forget: %d commits", c.Len())
	}
	fetch(webPortal, now)
	c.Reset()
	if c.Len() != 0 {
		t.Errorf("after Reset: %d commits", c.Len())
	}
}
