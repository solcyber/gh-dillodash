package ghapi

import (
	"context"
	"io"
	"net/http"
	"testing"
)

// TestWorkflowHeadRuns: a workflow file's runs on one head go to the
// workflow's own runs listing with head_sha, 100 a page; without a head
// the listing pages through the newest runs.
func TestWorkflowHeadRuns(t *testing.T) {
	s := newServer(t)
	var queries []string
	s.handle("GET", "/repos/acme/infra/actions/workflows/preflight.yml/runs", func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"workflow_runs":[{"id":7,"head_sha":"abc","status":"completed","conclusion":"success","path":".github/workflows/preflight.yml"}]}`)
	})
	cl := s.client(t)
	runs, err := cl.WorkflowHeadRuns(context.Background(), infra, "preflight.yml", "abc", 1)
	if err != nil || len(runs) != 1 || runs[0].ID != 7 || runs[0].HeadSHA != "abc" {
		t.Fatalf("runs %+v %v", runs, err)
	}
	if _, err := cl.WorkflowHeadRuns(context.Background(), infra, "preflight.yml", "", 2); err != nil {
		t.Fatal(err)
	}
	if len(queries) != 2 || queries[0] != "per_page=100&page=1&head_sha=abc" || queries[1] != "per_page=100&page=2" {
		t.Errorf("queries %q", queries)
	}
}
