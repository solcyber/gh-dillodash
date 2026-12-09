package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

func (h *harness) setOn101(fn func(p *model.PR)) {
	h.gh.Mutate(func() {
		for _, p := range h.gh.Open[infra].PRs {
			if p.Number == 101 {
				fn(p)
			}
		}
		if d := h.gh.PRs[model.Ident{Repo: infra, Number: 101}]; d != nil {
			fn(d)
		}
	})
}

func (h *harness) refreshNow() {
	h.m.refresh(false)
	h.pump()
}

// TestARetargetIsANewQuestion: the same head on another base has another
// diff; the paths read for the old base never answer for the new one.
func TestARetargetIsANewQuestion(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.load()
	if got := h.sectionOf(101); got != "no review needed (1)" {
		t.Fatalf("on main: %q", got)
	}
	h.setOn101(func(p *model.PR) { p.BaseRefName = "develop" })
	h.gh.Mutate(func() {
		h.gh.Rules["acme/infra@develop"] = codeOwnerRule
		h.gh.Paths["acme/infra#101"] = ghapi.ChangedPaths{Head: strings.Repeat("a", 40), Base: "develop", Total: 2, Paths: []string{"notes/a.md", "terraform/main.tf"}}
	})
	h.refreshNow()
	if got := h.sectionOf(101); !strings.HasPrefix(got, "pull requests") {
		t.Errorf("retargeted, its diff has an owned file: %q", got)
	}
}

// TestAHigherCodeownersTakesOver: GitHub reads the first of
// .github/CODEOWNERS, CODEOWNERS, docs/CODEOWNERS; a file added higher
// up takes over at once.
func TestAHigherCodeownersTakesOver(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.gh.Mutate(func() {
		h.gh.FileData = map[string][]byte{"acme/infra:CODEOWNERS": []byte(laneOwners)}
	})
	h.load()
	if got := h.sectionOf(101); got != "no review needed (1)" {
		t.Fatalf("the root file's lane: %q", got)
	}
	h.gh.Mutate(func() {
		h.gh.FileData["acme/infra:.github/CODEOWNERS"] = []byte("* @acme/infra-approvers\n")
	})
	h.refreshNow()
	if got := h.sectionOf(101); !strings.HasPrefix(got, "pull requests") {
		t.Errorf(".github/CODEOWNERS owns everything now: %q", got)
	}
}

// TestCodeownersIsReadFromTheBase: the file on the PR's base branch is
// the one in force, not the default branch's.
func TestCodeownersIsReadFromTheBase(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.gh.Mutate(func() {
		h.gh.FileData["acme/infra@main:.github/CODEOWNERS"] = []byte("* @acme/infra-approvers\n")
	})
	h.load()
	if got := h.sectionOf(101); !strings.HasPrefix(got, "pull requests") {
		t.Errorf("main's own CODEOWNERS owns everything: %q", got)
	}
}

// TestGitHubsBlockReachesTheDetail: a PR GitHub blocks with no check
// running is a review owed everywhere: the list, the detail and A.
func TestGitHubsBlockReachesTheDetail(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.gh.Mutate(func() { h.gh.Rules["acme/infra@main"] = model.BranchRules{Known: true, CodeOwner: true} })
	h.setOn101(func(p *model.PR) { p.MergeStateStatus = "BLOCKED" })
	h.load()
	if got := h.sectionOf(101); !strings.HasPrefix(got, "pull requests") {
		t.Fatalf("the list: %q", got)
	}
	h.selectPR101()
	h.named("enter")
	var asked []string
	h.m.tp.Confirm = func(q string) bool { asked = append(asked, q); return false }
	h.key('A')
	for _, q := range asked {
		if strings.Contains(q, "needs no review") {
			t.Errorf("A says no review is needed on a PR GitHub blocks: %q", q)
		}
	}
	if s := h.screen(); strings.Contains(s, "no review needed") {
		t.Errorf("the detail says no review is needed:\n%s", s)
	}
}

func TestReviewersByPathIsAReviewOwed(t *testing.T) {
	h := noReviewWorld(t, "notes/a.md")
	h.gh.Mutate(func() {
		h.gh.Rules["acme/infra@main"] = model.BranchRules{Known: true, CodeOwner: true, ReviewersByPath: true}
	})
	h.load()
	if got := h.sectionOf(101); !strings.HasPrefix(got, "pull requests") {
		t.Errorf("a rule naming reviewers by path: %q", got)
	}
}

func (h *harness) selectPR101() {
	h.t.Helper()
	for i, r := range h.m.rows {
		if p, ok := r.Item.(*model.PR); ok && r.Kind == "pr" && p.Number == 101 && !pinned(r) {
			h.m.selected = i
			return
		}
	}
	h.t.Fatal("#101 is not listed")
}
