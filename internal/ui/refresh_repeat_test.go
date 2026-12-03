package ui

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestOwnersCovered: the org search covers the requested repos only
// when every one's owner is a requested org (in any case).
func TestOwnersCovered(t *testing.T) {
	reqs := []model.Repo{{Owner: "acme", Name: "api"}, {Owner: "Acme", Name: "web"}}
	if !ownersCovered(reqs, []string{"ACME"}) {
		t.Error("acme covers both")
	}
	if ownersCovered(append(reqs, model.Repo{Owner: "globex", Name: "x"}), []string{"acme"}) {
		t.Error("a repo of another owner is not covered")
	}
	if ownersCovered(reqs, nil) {
		t.Error("no orgs cover nothing")
	}
}

// TestRequestedSearchOnlyWhenOrgsFallShort: with requested_orgs over
// every requested repo's owner, the requested repos are not searched
// on their own; when the org search comes back cut short, or fails,
// they are, and their PRs are listed.
func TestRequestedSearchOnlyWhenOrgsFallShort(t *testing.T) {
	h, advance := budgetHarness(t)
	h.m.Init()
	h.pump()
	if n := readsOf(h, "requested"); n != 0 {
		t.Fatalf("the requested repos were searched beside the org: %d", n)
	}
	listed := func(name string) bool {
		return slices.ContainsFunc(h.m.allPRs, func(p *model.PR) bool { return p.Repo == acmeRepo(name) })
	}
	if !listed("api") || !listed("labs") {
		t.Fatal("the org search did not list the requested repos' PRs")
	}
	// a busy org: its search hit its page
	h.gh.Mutate(func() { h.gh.OrgsCapped = true })
	advance(300 * time.Second)
	h.m.refresh(false)
	h.pump()
	if n := readsOf(h, "requested"); n != 1 || !listed("api") {
		t.Errorf("capped org search: %d requested searches, api listed %v", n, listed("api"))
	}
	// the org search fails: the requested repos still show
	h.gh.Mutate(func() {
		h.gh.OrgsCapped = false
		h.gh.Fail["requested_orgs"] = errors.New("HTTP 502")
	})
	advance(300 * time.Second)
	h.m.refresh(false)
	h.pump()
	if n := readsOf(h, "requested"); n != 2 || !listed("api") {
		t.Errorf("failed org search: %d requested searches, api listed %v", n, listed("api"))
	}
}

// TestRequestedSearchWhenAnOwnerIsNotCovered: a requested repo outside
// the requested orgs keeps the requested repos' own search.
func TestRequestedSearchWhenAnOwnerIsNotCovered(t *testing.T) {
	h := newHarness(t)
	other := model.Repo{Owner: "globex", Name: "tools"}
	h.m.requested = []model.Repo{other}
	h.m.cfg.Reviews.Requested = h.m.requested
	h.m.cfg.Reviews.RequestedOrgs = []string{"acme"}
	p := pr(other, 9, "a tool", "bob", false)
	h.gh.Requested = []*model.PR{p}
	h.load()
	if n := h.gh.Reads["requested"]; n != 1 {
		t.Errorf("requested searches = %d, want 1", n)
	}
	if !slices.ContainsFunc(h.m.allPRs, func(x *model.PR) bool { return x.Ident() == p.Ident() }) {
		t.Error("the requested repo's PR is not listed")
	}
}

// TestSessionMemoryPrunedToView: an approval given here and a deploy D
// read are kept while their PR is in view, and dropped once it leaves.
func TestSessionMemoryPrunedToView(t *testing.T) {
	h := newHarness(t)
	h.load()
	p := h.m.allPRs[0]
	h.m.MarkApproved(p)
	if _, err := h.m.deployCache.Fetch(h.m.ctx, h.gh, infra, "f0rgotten", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	h.key('r')
	if _, ok := h.m.approvedByMe[p.Ident()]; !ok {
		t.Fatal("an approval of a PR in view was dropped")
	}
	if n := h.m.deployCache.Len(); n != 0 {
		t.Errorf("a deploy of no PR in view is kept: %d", n)
	}
	h.gh.Mutate(func() {
		lr := h.gh.Open[infra]
		lr.PRs = slices.DeleteFunc(slices.Clone(lr.PRs), func(x *model.PR) bool { return x.Ident() == p.Ident() })
		h.gh.Open[infra] = lr
	})
	h.key('r')
	if _, ok := h.m.approvedByMe[p.Ident()]; ok {
		t.Error("the approval of a PR that left the list is kept")
	}
}

// TestAheadPrunedToView: the stale approval's compare is kept while the
// PR is listed and dropped once it leaves.
func TestAheadPrunedToView(t *testing.T) {
	h := newHarness(t)
	h.approveOn(101, "alice", oldHead)
	h.gh.Compares = map[string]ghapi.CompareResult{oldHead + "..." + strings.Repeat("a", 40): {AheadBy: 3}}
	h.load()
	if len(h.m.ahead.n) != 1 {
		t.Fatalf("ahead cache %v", h.m.ahead.n)
	}
	h.gh.Mutate(func() {
		lr := h.gh.Open[infra]
		lr.PRs = lr.PRs[1:]
		h.gh.Open[infra] = lr
	})
	h.key('r')
	if len(h.m.ahead.n) != 0 {
		t.Errorf("ahead cache after the PR left: %v", h.m.ahead.n)
	}
}
