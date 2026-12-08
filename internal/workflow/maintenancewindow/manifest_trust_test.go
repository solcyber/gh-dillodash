package maintenancewindow

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

// A labeled issue is a night's manifest only when its title is the
// night's manifest title (and a night in its block is that night), and
// it was opened by the conductor bot or a [bots] login.
func TestManifestNeedsTitleAndAuthor(t *testing.T) {
	cfg := testCfg()
	mw := cfg.MaintenanceWindow
	block := map[string]any{"night": "2026-10-22", "phase": "open", "items": []any{}}
	wrongTitle := manifestIssue(3552, block, "Notes for the window", "window-manifest")
	otherNight := manifestIssue(3553, block, "Window 2026-10-23 23:00 ET", "window-manifest")
	if m := ParseManifests([]*model.Issue{wrongTitle, otherNight}, mw); len(m) != 0 {
		t.Errorf("an issue titled otherwise is not a manifest: %v", m)
	}

	w := New(mw, cfg.TerraformApprove)
	w.relQueued.Store(true)
	app := wftest.New(cfg, "alice")
	stranger := manifestFor(3550, "2026-10-22", "open", []map[string]any{{"id": "#3549", "pr": 3549}}, nil)
	stranger.Author = model.Actor{Login: "carol"}
	conductor := manifestFor(3551, "2026-10-22", "open", nil, nil)
	app.Fake.Labelled = map[model.Repo]map[string][]*model.Issue{infra: {"window-manifest": {stranger, conductor}}}
	s, _, err := w.Refresh(context.Background(), app.Fake, cfg.Reviews.Repos, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	st := s.(*State)
	if m := st.Manifests["2026-10-22"]; m == nil || m.Issue != 3551 {
		t.Errorf("the conductor's manifest, not carol's lower-numbered one: %+v", m)
	}
	for _, i := range st.Issues {
		if i.Number == 3550 {
			t.Error("carol's issue is not a manifest issue")
		}
	}
}

// A manifest item id is put into the cancel only when it is a rel: id
// of that same release.
func TestCancelTextChecksTheManifestID(t *testing.T) {
	_, w := newApp(testCfg())
	rel := &model.PR{Repo: portal, Number: 124}
	for _, id := range []string{"rel:web-portal#124\n/release", "rel:web-portal#9", "#124", "rel:web-portal#124 x"} {
		if got := w.CancelText(rel, &Item{ID: id}); got != "/window-cancel rel:web-portal#124" {
			t.Errorf("id %q: %q", id, got)
		}
	}
	if got := w.CancelText(rel, &Item{ID: "rel:acme/web-portal#124"}); got != "/window-cancel rel:acme/web-portal#124" {
		t.Errorf("the manifest's own id: %q", got)
	}
}

// confirmAt moves the clock while the confirm is up.
type confirmAt struct {
	*wftest.App
	at time.Time
}

func (c confirmAt) Confirm(q string) bool {
	ok := c.App.Confirm(q)
	clock.Now = func() time.Time { return c.at }
	return ok
}

// A confirm left open past the cutoff posts nothing: the check runs
// again after the answer.
func TestDoWindowChecksAfterTheConfirm(t *testing.T) {
	cfg := testCfg()
	app, w := newApp(cfg)
	app.ViewName, app.DetailItm = "list", nil
	app.Picks, app.Confirms = []int{0}, []bool{true}
	open := WindowNights([]*model.Issue{manifestFor(4040, "2026-10-28", "open", nil, nil)}, "alice", cfg.MaintenanceWindow)["2026-10-28"]
	app.SetState(Name, &State{Nights: map[string]*Night{"2026-10-28": open}, Manifests: map[string]*Manifest{}})
	saved := clock.Now
	t.Cleanup(func() { clock.Now = saved })
	clock.Now = func() time.Time { return at("2026-10-28T14:00:00Z") } // 10:00 ET
	var a workflow.App = confirmAt{app, at("2026-10-29T02:00:00Z")}    // 22:00 ET, past the 21:00 cutoff
	w.DoWindow(a)
	if len(app.Questions) != 1 {
		t.Fatalf("the refusal came before the confirm, not after it: questions %q", app.Questions)
	}
	if len(app.Fake.CommentsPosted) != 0 || !strings.Contains(app.Last(), "/attend not posted:") {
		t.Errorf("nothing posted past the cutoff: %+v %q", app.Fake.CommentsPosted, app.Last())
	}
}
