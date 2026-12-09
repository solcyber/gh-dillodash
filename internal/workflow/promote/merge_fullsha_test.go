package promote

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestMergePromotionSendsTheFullHead: a row that holds a short head (the
// same commit as the PR's) merges with the full SHA just read: GitHub
// matches the expected head whole.
func TestMergePromotionSendsTheFullHead(t *testing.T) {
	w, app := newWF(t)
	listed := open(306, "stage", "promote/203-stage", "Promote #203 to stage: c", "aaaa306", 1)
	now := *listed
	now.HeadRefOid, now.MergeStateStatus = "aaaa306ffff", "CLEAN"
	app.Fake.PRs = map[model.Ident]*model.PR{listed.Ident(): &now}
	selectChange(app, &Change{Repo: web, First: merged(203, "dev", "feat/c", "c", "d203", 3), Promo: listed, Where: Promoting})
	app.Confirms = []bool{true}
	w.doPromote(app)
	if len(app.Fake.Merges) != 1 || app.Fake.Merges[0].SHA != "aaaa306ffff" {
		t.Fatalf("merges at the full head: %+v; log %v", app.Fake.Merges, app.Log)
	}
	if q := app.Questions[len(app.Questions)-1]; !strings.Contains(q, "at aaaa306 ") {
		t.Errorf("the confirm names the commit: %q", q)
	}
}
