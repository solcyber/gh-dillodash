package ui

import (
	"testing"
	"time"
)

// budgetPreflight turns on the terraform workflow's preflight read over
// the review repos. The fixture has no preflight run on any head, so
// both review repos are read on every refresh.
const budgetPreflight = `
[workflows.terraform_approve]
enabled = true
preflight_workflow = "preflight.yml"
`

// TestPreflightReadStartsWithTheRefresh: on a steady refresh the
// preflight reads go out while the list itself is still out, one per
// review repo, as many as on the first load: the early reads stand in
// for the refresh's own, they are not sent twice.
func TestPreflightReadStartsWithTheRefresh(t *testing.T) {
	h, advance := budgetHarness(t, budgetPreflight)
	first := measure(h, func() { h.m.Init() })
	if !h.m.fullyLoaded || h.m.errText != "" {
		t.Fatalf("the first load did not land whole: err %q", h.m.errText)
	}
	if n := first.reads["head_runs"]; n != len(budgetReview) {
		t.Errorf("first load: head_runs %d, want %d", n, len(budgetReview))
	}
	advance(300 * time.Second)
	before := readsOf(h, "head_runs")
	g := holdOp(h, "list")
	h.m.refresh(false)
	waitReads(t, h, "head_runs", before+len(budgetReview), "the list was held")
	g.release()
	h.pump()
	if n := readsOf(h, "head_runs") - before; n != len(budgetReview) {
		t.Errorf("steady refresh: head_runs %d, want %d", n, len(budgetReview))
	}
	if h.m.errText != "" {
		t.Errorf("err %q", h.m.errText)
	}
}

// TestRefreshBudgetWithPreflight: preflight_workflow adds one read per
// repo with an unpassed head to the first load and to a steady refresh,
// and nothing else.
func TestRefreshBudgetWithPreflight(t *testing.T) {
	base, advanceBase := budgetHarness(t)
	firstBase := measure(base, func() { base.m.Init() })
	advanceBase(300 * time.Second)
	steadyBase := measure(base, func() { base.m.refresh(false) })

	h, advance := budgetHarness(t, budgetPreflight)
	first := measure(h, func() { h.m.Init() })
	advance(300 * time.Second)
	steady := measure(h, func() { h.m.refresh(false) })
	t.Logf("first load:     %s", first)
	t.Logf("steady refresh: %s", steady)
	for _, c := range []struct {
		what       string
		got, below budget
	}{{"first load", first, firstBase}, {"steady refresh", steady, steadyBase}} {
		if n := c.got.reads["head_runs"]; n != len(budgetReview) {
			t.Errorf("%s: head_runs %d, want %d", c.what, n, len(budgetReview))
		}
		if c.got.rest-c.below.rest != len(budgetReview) || c.got.graphql != c.below.graphql {
			t.Errorf("%s: %s\n without preflight: %s", c.what, c.got, c.below)
		}
	}
}
