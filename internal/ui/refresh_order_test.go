package ui

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow/promote"
	"github.com/solcyber/gh-dillodash/internal/workflow/releasepr"
)

// readsOf is the fake's count of op, read under its lock (the refresh
// is still reading).
func readsOf(h *harness, op string) int {
	n := 0
	h.gh.Mutate(func() { n = h.gh.Reads[op] })
	return n
}

// waitReads waits until op has been read at least n times while
// something else is held, or fails.
func waitReads(t *testing.T, h *harness, op string, n int, while string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for readsOf(h, op) < n {
		if time.Now().After(deadline) {
			t.Fatalf("%s read %d times while %s, want %d", op, readsOf(h, op), while, n)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestRefreshDoesNotWaitOnPromote: with promote's searches held, the
// list's CI, the releases' CI and deploys, the waiting runs and the
// open detail are all read; promote's rows land when it does, in the
// same refresh.
func TestRefreshDoesNotWaitOnPromote(t *testing.T) {
	h, advance := budgetHarness(t)
	h.m.Init()
	h.pump()
	advance(time.Hour) // the CI and deploy caches have all gone stale
	h.m.ci.Reset()
	h.m.detail, h.m.detailKind = &model.PR{Repo: acmeRepo("infra"), Number: 101}, "pr"
	ciBefore, detailBefore := readsOf(h, "workflow_runs"), readsOf(h, "pr_detail")
	g := holdOp(h, "promote_prs")
	h.m.refresh(false)
	// the list's 13 heads, the 4 open releases' heads, the 4 merged
	// releases' deploys
	waitReads(t, h, "workflow_runs", ciBefore+13+4+4, "promote was held")
	waitReads(t, h, "pr_detail", detailBefore+1, "promote was held")
	if !h.m.refreshing {
		t.Fatal("the refresh landed without promote")
	}
	g.release()
	h.pump()
	if st, _ := h.m.wfState[promote.Name].(*promote.State); st == nil || len(st.Changes()) == 0 {
		t.Error("promote's rows did not land with the refresh")
	}
	rel, _ := h.m.wfState[releasepr.Name].(*releasepr.State)
	if rel == nil {
		t.Fatal("no release state")
	}
	for _, pr := range rel.Releases {
		if pr.State == "OPEN" {
			if _, ok := h.m.ciClusters[pr.Ident()]; !ok {
				t.Errorf("release %s has no CI", pr.Ident())
			}
		}
	}
}

// TestWaitingRunsStartWithTheRefresh: the waiting runs are read while
// the list itself is still out.
func TestWaitingRunsStartWithTheRefresh(t *testing.T) {
	h, _ := budgetHarness(t)
	g := holdOp(h, "list")
	h.m.Init()
	waitReads(t, h, "repo_waiting_runs", len(budgetWaiting), "the list was held")
	g.release()
	h.pump()
	if !h.m.fullyLoaded {
		t.Error("the first load did not land")
	}
}
