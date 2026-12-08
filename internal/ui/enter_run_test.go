package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/waitingruns"
)

// TestEnterOpensTheRun: Enter on a waiting run refused with a message
// whose URL was cut off. It opens the run on GitHub, as o does; with no
// browser on the host it says the whole URL and copies nothing (Enter
// never asked for the clipboard; y does).
func TestEnterOpensTheRun(t *testing.T) {
	h := newHarness(t)
	wr := config.DefaultWaitingRuns()
	wr.Repos = []model.Repo{infra}
	h.m.cfg.WaitingRuns = wr
	set, err := workflow.NewSet(&workflow.Context{Config: h.m.cfg, Repos: h.m.repos}, waitingruns.New(wr))
	if err != nil {
		t.Fatal(err)
	}
	h.m.wf = set
	const url = "https://github.com/acme/infra/actions/runs/4242"
	h.gh.RepoRuns = map[model.Repo][]model.WorkflowRun{infra: {{ID: 4242, RunNumber: 17, Name: "deploy", Status: "waiting",
		HeadSHA: strings.Repeat("d", 40), HeadBranch: "main", Event: "workflow_dispatch", Actor: model.Actor{Login: "bob"},
		HTMLURL: url, CreatedAt: t0.Add(-time.Hour)}}}
	h.load()
	pick := func() {
		for i, r := range h.m.rows {
			if r.Kind == waitingruns.RowRun && !pinned(r) {
				h.m.selected = i
				return
			}
		}
		t.Fatalf("no run row:\n%s", h.screen())
	}
	pick()
	h.named("enter")
	if len(h.opened) != 1 || h.opened[0] != url || h.m.view != ViewList {
		t.Fatalf("Enter opened %q (view %s, status %q)", h.opened, h.m.view, h.m.status)
	}
	if !strings.Contains(h.m.status, "opened "+url) {
		t.Errorf("status %q", h.m.status)
	}

	h.m.tp.OpenURL = func(string) bool { return false } // over SSH
	pick()
	h.named("enter")
	if len(h.copied) != 0 {
		t.Errorf("Enter copied %q", h.copied)
	}
	if !strings.HasPrefix(h.m.status, "no browser on this host") || !strings.HasSuffix(h.m.status, ": "+url) {
		t.Errorf("no browser: %q", h.m.status)
	}
}
