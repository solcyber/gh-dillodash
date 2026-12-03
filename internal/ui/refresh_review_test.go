package ui

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestOrgSearchPartlyFailedFallsBack: one of the org request's searches
// failed (the request itself answered): the requested repos are read on
// their own, and their PRs stay listed.
func TestOrgSearchPartlyFailedFallsBack(t *testing.T) {
	h, _ := budgetHarness(t)
	h.gh.OrgsPartial = true
	h.m.Init()
	h.pump()
	if n := readsOf(h, "requested"); n != 1 {
		t.Errorf("requested searches = %d, want 1", n)
	}
	if !slices.ContainsFunc(h.m.allPRs, func(p *model.PR) bool { return p.Repo == acmeRepo("api") }) {
		t.Error("the requested repos' PRs went with the failed search")
	}
}

// TestShortOrgSearchReadsRequestedBeside: after an org search that fell
// short, the next refresh reads the requested repos beside it, not
// after it.
func TestShortOrgSearchReadsRequestedBeside(t *testing.T) {
	h, advance := budgetHarness(t)
	h.gh.OrgsCapped = true
	h.m.Init()
	h.pump()
	if !h.m.orgShort {
		t.Fatal("a capped org search is not remembered")
	}
	before := readsOf(h, "requested")
	g := holdOp(h, "requested_orgs")
	advance(300 * time.Second)
	h.m.refresh(false)
	waitReads(t, h, "requested", before+1, "the org search was held")
	g.release()
	h.pump()
	if n := readsOf(h, "requested"); n != before+1 {
		t.Errorf("requested searches this refresh = %d, want 1", n-before)
	}
}

// relState is a workflow state with PRs of its own (CIProvider).
type relState struct{ prs []*model.PR }

func (s *relState) CIPRs() []*model.PR { return s.prs }

// relStub lists one PR of its own; failing, it gives no state and keeps
// its last (as a workflow stopped by a rate limit or a panic does).
type relStub struct {
	workflow.Base
	pr   *model.PR
	fail bool
}

func (*relStub) Name() string { return "rel" }
func (r *relStub) Refresh(context.Context, ghapi.Client, []model.Repo, []*model.PR, []*model.Issue) (workflow.State, []string, error) {
	if r.fail {
		panic("boom")
	}
	return &relState{prs: []*model.PR{r.pr}}, nil, nil
}
func (*relStub) Apply(app workflow.App, s workflow.State) {
	if st, ok := s.(*relState); ok && st != nil {
		app.SetState("rel", st)
	}
}

// TestApprovalKeptWhenAWorkflowGivesNoState: a workflow that gives no
// state this refresh keeps its last one on screen, and the approvals of
// its PRs given here are kept with it.
func TestApprovalKeptWhenAWorkflowGivesNoState(t *testing.T) {
	h := newHarness(t)
	rel := pr(portal, 44, "release 44", "release-bot", false)
	stub := &relStub{pr: rel}
	set, err := workflow.NewSet(nil, stub)
	if err != nil {
		t.Fatal(err)
	}
	h.m.wf = set
	h.load()
	h.m.MarkApproved(rel)
	stub.fail = true
	h.key('r')
	if _, ok := h.m.approvedByMe[rel.Ident()]; !ok {
		t.Error("the approval of a PR still on screen was dropped")
	}
}
