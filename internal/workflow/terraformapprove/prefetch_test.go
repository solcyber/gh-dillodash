package terraformapprove

import (
	"context"
	"errors"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

var _ workflow.Prefetcher = (*Workflow)(nil)

// TestPrefetchReadsWhatTheLastRefreshRead: the first refresh prefetches
// nothing (it knows no heads); after it, Prefetch reads the repos it
// read, and Refresh uses those runs instead of reading again. A repo the
// early read failed on is read by Refresh.
func TestPrefetchReadsWhatTheLastRefreshRead(t *testing.T) {
	t0 := at("2026-10-22T18:00:00Z")
	cfg := testCfg()
	cfg.TerraformApprove.PreflightWorkflow = "preflight.yml"
	cfg.TerraformApprove.Repos = []model.Repo{infra, web}
	w := New(cfg.TerraformApprove, nil)
	gh := fake.New("alice")
	gh.FileRuns = map[string][]model.WorkflowRun{
		"acme/infra:preflight.yml": {pfRun(1, "in_progress", "", t0)},
	}
	prs := func() []*model.PR {
		return []*model.PR{{Repo: infra, Number: 1, State: "OPEN", HeadRefOid: pfHead}}
	}
	ctx := context.Background()
	w.Prefetch(ctx, gh, nil)
	if _, _, err := w.Refresh(ctx, gh, nil, prs(), nil); err != nil {
		t.Fatal(err)
	}
	if n := gh.Reads["head_runs"]; n != 1 {
		t.Fatalf("first refresh: %d reads, want 1", n)
	}

	// the head is still running: the next refresh's read goes out early
	w.Prefetch(ctx, gh, nil)
	<-w.pf.early.done
	if n := gh.Reads["head_runs"]; n != 2 {
		t.Fatalf("after Prefetch: %d reads, want 2", n)
	}
	gh.FileRuns["acme/infra:preflight.yml"] = []model.WorkflowRun{pfRun(1, "completed", "failure", t0)}
	again := prs()
	st, _, err := w.Refresh(ctx, gh, nil, again, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := gh.Reads["head_runs"]; n != 2 {
		t.Errorf("Refresh after Prefetch: %d reads in all, want still 2", n)
	}
	w.Annotate(again, nil, st)
	if p, ok := PreflightOf(again[0], nil); !ok || p.State != PreflightRunning {
		t.Errorf("verdict from the early read: %+v %v", p, ok)
	}

	// an early read that failed is read again, and its answer is used
	gh.Fail["head_runs"] = errors.New("boom")
	w.Prefetch(ctx, gh, nil)
	<-w.pf.early.done
	delete(gh.Fail, "head_runs")
	again = prs()
	st, warns, err := w.Refresh(ctx, gh, nil, again, nil)
	if err != nil || len(warns) != 0 {
		t.Fatalf("err %v warnings %v", err, warns)
	}
	if n := gh.Reads["head_runs"]; n != 4 {
		t.Errorf("after a failed early read: %d reads in all, want 4", n)
	}
	w.Annotate(again, nil, st)
	if p, ok := PreflightOf(again[0], nil); !ok || p.State != PreflightFailed {
		t.Errorf("verdict after the re-read: %+v %v", p, ok)
	}
}
