package promote

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestMergePromotionPinsTheListedHead: P merges the promotion the row
// showed. A push since the list read it is said, not merged, and the
// confirm names the commit that merges.
func TestMergePromotionPinsTheListedHead(t *testing.T) {
	w, app := newWF(t)
	listed := open(306, "stage", "promote/203-stage", "Promote #203 to stage: c", "aaaa306aaaa", 1)
	now := *listed
	now.HeadRefOid, now.MergeStateStatus = "bbbb306bbbb", "CLEAN"
	app.Fake.PRs = map[model.Ident]*model.PR{listed.Ident(): &now}
	selectChange(app, &Change{Repo: web, First: merged(203, "dev", "feat/c", "c", "d203", 3), Promo: listed, Where: Promoting})
	app.Confirms = []bool{true}
	w.doPromote(app)
	if len(app.Fake.Merges) != 0 {
		t.Fatalf("a moved head is not merged: merges %+v; log %v", app.Fake.Merges, app.Log)
	}
	if !strings.Contains(app.Last(), "moved from aaaa306 to bbbb306") {
		t.Errorf("says the head moved: %q", app.Last())
	}

	now.HeadRefOid = listed.HeadRefOid
	app.Confirms = []bool{true}
	w.doPromote(app)
	if len(app.Fake.Merges) != 1 || app.Fake.Merges[0].SHA != "aaaa306aaaa" {
		t.Fatalf("merges at the listed head: %+v; log %v", app.Fake.Merges, app.Log)
	}
	if q := app.Questions[len(app.Questions)-1]; !strings.Contains(q, "aaaa306") {
		t.Errorf("the confirm names the commit: %q", q)
	}
}
