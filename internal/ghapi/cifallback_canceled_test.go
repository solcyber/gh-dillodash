package ghapi

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestClusterRunsCanceledDuplicate: the Actions route lists a canceled
// run of a workflow first, beside a run of the same workflow on the
// same commit that passed (both started by one push and a synchronize):
// the cluster passes, and names nothing as failed.
func TestClusterRunsCanceledDuplicate(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	runs := []model.WorkflowRun{
		{Name: "Review", Path: ".github/workflows/review.yml", Status: "completed", Conclusion: "success", CreatedAt: at},
		{Name: "Schema gate", Path: ".github/workflows/schema.yml", Status: "completed", Conclusion: "cancelled", CreatedAt: at},
		{Name: "Lint", Path: ".github/workflows/lint.yml", Status: "completed", Conclusion: "success", CreatedAt: at},
		{Name: "Schema gate", Path: ".github/workflows/schema.yml", Status: "completed", Conclusion: "success", CreatedAt: at},
	}
	e := clusterRuns(runs, at)
	if len(e.cluster.Failed) != 0 || !e.settled {
		t.Errorf("cluster = %+v settled=%v, want three passes", e.cluster, e.settled)
	}
}
