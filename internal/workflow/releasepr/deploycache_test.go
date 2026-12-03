package releasepr

import (
	"context"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestDeployCacheOutlastsTheRefresh: the settled deploys are trusted
// past refresh_secs, and r (Flush) forgets them.
func TestDeployCacheOutlastsTheRefresh(t *testing.T) {
	cfg := config.Default()
	cfg.Reviews.Repos = []model.Repo{infra}
	cfg.Display.RefreshSecs = 300
	cfg.ReleasePR = config.DefaultReleasePR()
	w := New(&workflow.Context{Config: cfg, Repos: cfg.Reviews.Repos})
	if w.deploy.SettledFor != deploys.SettledFor(5*time.Minute) {
		t.Errorf("SettledFor = %v", w.deploy.SettledFor)
	}
	if _, err := w.deploy.Fetch(context.Background(), fake.New("alice"), portal, "m1", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	var f workflow.Flusher = w
	f.Flush()
	if w.deploy.Len() != 0 {
		t.Errorf("after Flush: %d deploys kept", w.deploy.Len())
	}
}
