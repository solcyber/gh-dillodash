package ghapi

import (
	"context"
	"io"
	"net/http"
	"testing"
)

// TestWorkflowBranchRuns: a workflow file's runs on one branch go to the
// workflow's own runs listing with the branch filter, escaped, 100 a
// page.
func TestWorkflowBranchRuns(t *testing.T) {
	s := newServer(t)
	var queries []string
	s.handle("GET", "/repos/acme/infra/actions/workflows/preflight.yml/runs", func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"workflow_runs":[{"id":7,"head_branch":"main","status":"completed","conclusion":"failure","head_repository":{"full_name":"acme/infra"}}]}`)
	})
	cl := s.client(t)
	runs, err := cl.WorkflowBranchRuns(context.Background(), infra, "preflight.yml", "main", 1)
	if err != nil || len(runs) != 1 || runs[0].ID != 7 || runs[0].HeadBranch != "main" || runs[0].HeadRepository.FullName != "acme/infra" {
		t.Fatalf("runs %+v %v", runs, err)
	}
	if _, err := cl.WorkflowBranchRuns(context.Background(), infra, "preflight.yml", "rel/a b", 2); err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 || queries[0] != "per_page=100&page=1&branch=main" || queries[1] != "per_page=100&page=2&branch=rel%2Fa+b" {
		t.Errorf("queries %q", queries)
	}
}
