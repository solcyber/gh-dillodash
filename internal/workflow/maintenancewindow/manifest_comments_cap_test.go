package maintenancewindow

import (
	"context"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

// TestAManifestReadInPartSaysSo: a manifest with more comments than the
// read returns (the last 100) warns, since attendance and who posted a
// command are read from those comments.
func TestAManifestReadInPartSaysSo(t *testing.T) {
	cfg := testCfg()
	mw := cfg.MaintenanceWindow
	w := New(mw, cfg.TerraformApprove)
	w.relQueued.Store(true)
	app := wftest.New(cfg, "alice")
	busy := manifestFor(3551, "2026-10-22", "open", nil, nil)
	busy.Comments.TotalCount = 130
	busy.Comments.Nodes = make([]model.Comment, 100)
	app.Fake.Labelled = map[model.Repo]map[string][]*model.Issue{infra: {"window-manifest": {busy}}}
	_, warns, err := w.Refresh(context.Background(), app.Fake, cfg.Reviews.Repos, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(warns, "\n"); !strings.Contains(got, "#3551 has 130 comments and only the last 100 were read") {
		t.Errorf("no word of the comments left unread: %q", warns)
	}
}
