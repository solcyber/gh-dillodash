package releasepr

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestNowCommandFromADismissedApprover: an approver's command counts
// after their approval was dismissed (a re-cut, a window re-queue), and
// on a row read without its reviews (GitHub nulled the full node); a
// stranger's still does not.
func TestNowCommandFromADismissedApprover(t *testing.T) {
	w := &Workflow{nowRE: ReleaseNowRE("", 1), bots: config.BotsConfig{}}
	cmd := func(login string) model.Comment {
		return model.Comment{Author: model.Actor{Login: login}, Body: `/release-now "the fix is needed tonight"`}
	}
	pr := &model.PR{}
	pr.LatestReviews.Nodes = []model.Review{{Author: model.Actor{Login: "carol"}, State: "DISMISSED"}}
	if !w.isNowCommand(pr, cmd("carol")) {
		t.Error("a dismissed approver's command does not count")
	}
	if w.isNowCommand(pr, cmd("mallory")) {
		t.Error("a stranger's command counts")
	}
	if !w.isNowCommand(&model.PR{}, cmd("carol")) {
		t.Error("on a row without reviews the command does not count")
	}
}
