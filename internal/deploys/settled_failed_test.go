package deploys

import (
	"context"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestFailedDeployRecheckedSoon: a failed or canceled deploy is read
// again after two minutes, whatever SettledFor says, so a re-run shows
// within a poll or two.
func TestFailedDeployRecheckedSoon(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	for _, concl := range []string{"failure", "cancelled"} {
		gh := fake.New("alice")
		gh.Runs = map[string][]model.WorkflowRun{"m1": {run(1, "deploy", "completed", concl, time.Hour, now)}}
		c := &Cache{SettledFor: SettledFor(5 * time.Minute)}
		for _, at := range []time.Duration{0, time.Minute, 2*time.Minute + time.Second} {
			if _, err := c.Fetch(context.Background(), gh, webPortal, "m1", false, now.Add(at)); err != nil {
				t.Fatal(err)
			}
		}
		if n := gh.Reads["workflow_runs"]; n != 2 {
			t.Errorf("%s: %d reads in two minutes and a second, want 2", concl, n)
		}
	}
}
