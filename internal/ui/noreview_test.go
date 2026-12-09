package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock/clocktest"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// a CODEOWNERS with a review-free notes lane and one file owned again
const laneOwners = `* @acme/infra-approvers
/notes/
/notes/expiry.md @acme/infra-approvers
`

var codeOwnerRule = model.BranchRules{Known: true, CodeOwner: true, RequiredChecks: []string{"preflight"}}

// noReviewWorld is the harness with #101 changing paths on a branch
// whose rules ask for a code owner and no approvals.
func noReviewWorld(t *testing.T, paths ...string) *harness {
	t.Helper()
	h := newHarness(t)
	h.gh.Mutate(func() {
		h.gh.Rules = map[string]model.BranchRules{"acme/infra@main": codeOwnerRule}
		h.gh.FileData = map[string][]byte{"acme/infra:.github/CODEOWNERS": []byte(laneOwners)}
		h.gh.Paths = map[string]ghapi.ChangedPaths{"acme/infra#101": {Head: strings.Repeat("a", 40), Base: "main", Total: len(paths), Paths: paths}}
	})
	return h
}

func (h *harness) rowOf(n int) (workflow.Row, bool) {
	for _, r := range h.m.rows {
		if p, ok := r.Item.(*model.PR); ok && r.Kind == "pr" && p.Number == n && !pinned(r) {
			return r, true
		}
	}
	return workflow.Row{}, false
}

// sectionOf is the header above the first unpinned row of PR n.
func (h *harness) sectionOf(n int) string {
	head := ""
	for _, r := range h.m.rows {
		if pinned(r) {
			continue
		}
		if r.Kind == "header" {
			head, _ = r.Item.(string)
			continue
		}
		if p, ok := r.Item.(*model.PR); ok && p.Number == n {
			return head
		}
	}
	return ""
}

func TestANoReviewPRGetsItsOwnSection(t *testing.T) {
	h := noReviewWorld(t, "notes/2026-01-02-a-thing.md", "notes/deep/b.md")
	h.load()
	if got := h.sectionOf(101); got != "no review needed (1)" {
		t.Fatalf("#101 is under %q, want the no-review section\n%s", got, h.screen())
	}
	r, _ := h.rowOf(101)
	if turn := h.m.turnOf(r); turn.Kind == workflow.TurnYou {
		t.Errorf("a PR nobody owes a review is nobody's turn: %+v", turn)
	}
	if c := h.m.countTurns(); c.you > 0 {
		t.Errorf("nothing is on the viewer: %+v", c)
	}
	s := h.screen()
	for _, want := range []string{"no review needed", "auto-merge NOT armed"} {
		if !strings.Contains(s, want) {
			t.Errorf("the screen lacks %q:\n%s", want, s)
		}
	}
	for _, r := range h.m.rows {
		if p, ok := r.Item.(*model.PR); ok && pinned(r) && p.Number == 101 {
			t.Errorf("#101 is pinned under your turn:\n%s", s)
		}
	}
}

func TestAnOwnedPathKeepsTheReview(t *testing.T) {
	for name, paths := range map[string][]string{
		"a file outside the lane":    {"notes/a.md", "terraform/main.tf"},
		"a file the lane owns again": {"notes/expiry.md"},
	} {
		h := noReviewWorld(t, paths...)
		h.load()
		if got := h.sectionOf(101); !strings.HasPrefix(got, "pull requests") {
			t.Errorf("%s: #101 is under %q, want pull requests", name, got)
		}
		r, _ := h.rowOf(101)
		if turn := h.m.turnOf(r); turn.Kind != workflow.TurnYou {
			t.Errorf("%s: a review owed is the viewer's turn: %+v", name, turn)
		}
	}
}

// TestEveryDoubtIsAReviewOwed: whatever can't be read or applied leaves
// the PR where it was, awaiting a review.
func TestEveryDoubtIsAReviewOwed(t *testing.T) {
	head := strings.Repeat("a", 40)
	for name, change := range map[string]func(h *harness){
		"rules without a code owner": func(h *harness) {
			h.gh.Rules["acme/infra@main"] = model.BranchRules{Known: true}
		},
		"rules asking for an approval": func(h *harness) {
			h.gh.Rules["acme/infra@main"] = model.BranchRules{Known: true, CodeOwner: true, Approvals: 1}
		},
		"rules not read": func(h *harness) {
			h.gh.Fail["rules"] = &ghapi.Error{Status: 502, Message: "Bad Gateway"}
		},
		"no CODEOWNERS anywhere": func(h *harness) {
			h.gh.FileData = map[string][]byte{}
		},
		"a CODEOWNERS that can't be applied": func(h *harness) {
			h.gh.FileData["acme/infra:.github/CODEOWNERS"] = []byte("* @acme/infra-approvers\n!/notes/x\n/notes/\n")
		},
		"CODEOWNERS not read": func(h *harness) {
			h.gh.Fail["contents"] = &ghapi.Error{Status: 500, Message: "Server Error"}
		},
		"paths not read": func(h *harness) {
			h.gh.Paths = nil
		},
		"more paths than one read": func(h *harness) {
			h.gh.Paths["acme/infra#101"] = ghapi.ChangedPaths{Head: head, Base: "main", Total: 101, Paths: []string{"notes/a.md"}}
		},
		"a rename": func(h *harness) {
			h.gh.Paths["acme/infra#101"] = ghapi.ChangedPaths{Head: head, Base: "main", Total: 1, Paths: []string{"notes/a.md"}, Renamed: true}
		},
		"paths for another head": func(h *harness) {
			h.gh.Paths["acme/infra#101"] = ghapi.ChangedPaths{Head: strings.Repeat("b", 40), Base: "main", Total: 1, Paths: []string{"notes/a.md"}}
		},
		"changes requested": func(h *harness) {
			for _, p := range h.gh.Open[infra].PRs {
				if p.Number == 101 {
					p.Opinions.Nodes = []model.Review{{Author: model.Actor{Login: "carol"}, State: "CHANGES_REQUESTED"}}
				}
			}
		},
		"GitHub blocks it on a code owner": func(h *harness) {
			// every required check passed, and the branch still blocks:
			// the reading of CODEOWNERS is wrong somewhere, GitHub wins
			h.gh.Rules["acme/infra@main"] = model.BranchRules{Known: true, CodeOwner: true}
			for _, p := range h.gh.Open[infra].PRs {
				if p.Number == 101 {
					p.MergeStateStatus = "BLOCKED"
				}
			}
		},
	} {
		h := noReviewWorld(t, "notes/a.md")
		h.gh.Mutate(func() { change(h) })
		h.load()
		if got := h.sectionOf(101); !strings.HasPrefix(got, "pull requests") {
			t.Errorf("%s: #101 is under %q, want pull requests", name, got)
		}
	}
}

func TestAutoMergeArmedSaysSo(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.gh.Mutate(func() {
		for _, p := range h.gh.Open[infra].PRs {
			if p.Number == 101 {
				p.AutoMerge = &model.AutoMerge{EnabledAt: t0}
			}
		}
	})
	h.load()
	if s := h.screen(); !strings.Contains(s, "auto-merge armed") || strings.Contains(s, "NOT armed") {
		t.Errorf("armed reads armed:\n%s", s)
	}
	r, _ := h.rowOf(101)
	if turn := h.m.turnOf(r); turn.What != "auto-merge" {
		t.Errorf("an armed PR waits on GitHub: %+v", turn)
	}
}

func TestUnarmedPastPatienceTurnsRed(t *testing.T) {
	now := clocktest.Freeze(t, t0.Add(9*time.Minute))
	h := noReviewWorld(t, "notes/a.md")
	h.load()
	if label, style := noReviewNote(h.gh.Open[infra].PRs[0]); label != "auto-merge NOT armed" || style != "chip.state" {
		t.Errorf("within patience: %q %q", label, style)
	}
	now.Set(t0.Add(15 * time.Minute))
	if label, style := noReviewNote(h.gh.Open[infra].PRs[0]); label != "auto-merge NOT armed · 15m" || style != "chip.fail" {
		t.Errorf("past patience: %q %q", label, style)
	}
	r, _ := h.rowOf(101)
	if turn := h.m.turnOf(r); turn.What != "bob to arm auto-merge" {
		t.Errorf("unarmed waits on its author: %+v", turn)
	}
}

// TestApprovingANoReviewPRAsksFirst: A says nothing asks a review of it,
// and a no posts nothing.
func TestApprovingANoReviewPRAsksFirst(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.load()
	for i, r := range h.m.rows {
		if p, ok := r.Item.(*model.PR); ok && r.Kind == "pr" && p.Number == 101 {
			h.m.selected = i
			break
		}
	}
	h.named("enter")
	if h.m.view != ViewDetail {
		t.Fatalf("#101 did not open: %q", h.m.status)
	}
	var asked []string
	h.m.tp.Confirm = func(q string) bool { asked = append(asked, q); return false }
	h.key('A')
	if len(asked) != 1 || !strings.Contains(asked[0], "needs no review") || !strings.HasSuffix(asked[0], "Approve anyway?") {
		t.Fatalf("one question, saying no review is needed: %q", asked)
	}
	if n := len(h.gh.CallsFor("approve")); n != 0 {
		t.Errorf("a no posts nothing: %d approvals", n)
	}
	if !strings.Contains(h.m.status, "needs no review") {
		t.Errorf("the status says why: %q", h.m.status)
	}

	asked = nil
	h.m.tp.Confirm = func(q string) bool { asked = append(asked, q); return true }
	h.key('A')
	if calls := h.gh.CallsFor("approve"); len(calls) != 1 || len(asked) != 2 {
		t.Errorf("yes, then the usual question: one approval, two questions; got %d, %q", len(calls), asked)
	}
}

// TestPathsAreReadOncePerHead: a steady refresh does not read the
// changed paths again (the rules and CODEOWNERS it does, conditionally).
func TestPathsAreReadOncePerHead(t *testing.T) {
	now := clocktest.Freeze(t, t0)
	h := noReviewWorld(t, "notes/a.md")
	h.load()
	before := map[string]int{}
	h.gh.Mutate(func() {
		for _, op := range []string{"changed_paths"} {
			before[op] = h.gh.Reads[op]
		}
	})
	now.Set(t0.Add(time.Minute))
	h.m.refresh(false)
	h.pump()
	h.gh.Mutate(func() {
		for op, n := range before {
			if h.gh.Reads[op] != n {
				t.Errorf("%s read again: %d -> %d", op, n, h.gh.Reads[op])
			}
		}
	})
	if got := h.sectionOf(101); got != "no review needed (1)" {
		t.Errorf("still no review needed: %q", got)
	}
}
