package maintenancewindow

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestStrangerManifestStaysAnIssue: an issue someone labeled and titled
// like the night's manifest, not opened by the conductor, is neither
// drawn as the night's manifest nor taken from the issues list: the
// screen shows the manifest W posts to.
func TestStrangerManifestStaysAnIssue(t *testing.T) {
	cfg := testCfg()
	_, w := newApp(cfg)
	const mn = "2026-10-26"
	mine := &model.Issue{Repo: infra, Number: 3891, Title: "Window " + mn + " 23:00 ET", Labels: labelled("window-manifest"), Author: model.Actor{Login: bot}}
	theirs := &model.Issue{Repo: infra, Number: 12, Title: "Window " + mn + " 23:00 ET", Labels: labelled("window-manifest"), Author: model.Actor{Login: "mallory"}}
	if !w.Claims(workflow.Row{Kind: "issue", Item: mine}) {
		t.Error("the conductor's manifest is not claimed")
	}
	if w.Claims(workflow.Row{Kind: "issue", Item: theirs}) {
		t.Error("a stranger's labeled issue is claimed as a manifest")
	}
}
