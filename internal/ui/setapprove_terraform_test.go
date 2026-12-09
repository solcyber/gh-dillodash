package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/terraformapprove"
)

const planA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// tfDigest is a plan digest as the bot posts it, for run 100.
func tfDigest(stack, pid string, destroys int) string {
	return fmt.Sprintf("### plan `%s`\n\nPlan-id: `%s`\nPlan: 0 to add, 2 to change, %d to destroy.\nhttps://github.com/acme/infra/actions/runs/100\n", stack, pid, destroys)
}

// tfSetWorld is the set harness with the terraform workflow on, #103
// carrying one live plan (destroys as given) on its head.
func tfSetWorld(t *testing.T, destroys int) *harness {
	t.Helper()
	h := setWorld(t)
	ta := config.DefaultTerraformApprove()
	ta.DigestBot = "infra-bot"
	ta.Repos = []model.Repo{infra}
	h.m.cfg.TerraformApprove = ta
	set, err := workflow.NewSet(nil, terraformapprove.New(ta, nil))
	if err != nil {
		t.Fatal(err)
	}
	h.m.wf = set
	head := strings.Repeat("3", 40)
	h.gh.Mutate(func() {
		d := h.gh.PRs[model.Ident{Repo: infra, Number: 103}]
		d.Comments.Nodes = []model.Comment{{Author: model.Actor{Login: "infra-bot"}, CreatedAt: t0, Body: tfDigest("prod/07-warehouse", planA, destroys)}}
		d.Comments.TotalCount = 1
		h.gh.Runs = map[string][]model.WorkflowRun{head: {{ID: 100, Path: ".github/workflows/plan.yml", HeadSHA: head, Status: "completed", Conclusion: "success"}}}
	})
	h.refreshNow()
	return h
}

// TestASetPostsTheApproveThenTheReview: a terraform member gets the
// plain /approve, then a review pinned to its head; a plain member a
// review alone.
func TestASetPostsTheApproveThenTheReview(t *testing.T) {
	h := tfSetWorld(t, 0)
	h.mark(101, 103)
	var asked string
	h.m.tp.Confirm = func(q string) bool { asked = q; return true }
	h.key('A')
	if !strings.Contains(asked, "#103 at 3333333 — /approve aaaaaaaaaaaa… + review · applies at once") {
		t.Fatalf("the confirm shows #103's command: %q (status %q)", asked, h.m.status)
	}
	if got := h.gh.CallsFor("comment"); len(got) != 1 || got[0].Number != 103 || got[0].Body != "/approve "+planA {
		t.Errorf("one /approve on #103, byte for byte: %+v", got)
	}
	calls := h.gh.CallsFor("approve")
	if len(calls) != 2 || calls[1].Number != 103 || calls[1].SHA != strings.Repeat("3", 40) {
		t.Errorf("reviews on #101 and #103, pinned: %+v", calls)
	}
}

func TestASetLeavesOutAPlanThatDestroys(t *testing.T) {
	h := tfSetWorld(t, 2)
	h.mark(101, 103)
	var asked string
	h.m.tp.Confirm = func(q string) bool { asked = q; return true }
	h.key('A')
	if !strings.Contains(asked, "left out: #103 (it destroys 2 — approve it alone)") {
		t.Fatalf("#103 is left out: %q (status %q)", asked, h.m.status)
	}
	if n := len(h.gh.CallsFor("comment")); n != 0 {
		t.Errorf("no /approve posted: %d", n)
	}
	if calls := h.gh.CallsFor("approve"); len(calls) != 1 || calls[0].Number != 101 {
		t.Errorf("#101 alone is reviewed: %+v", calls)
	}
}
