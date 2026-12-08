package maintenancewindow

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestQueuedCommentsCachedByUpdatedAt: a queued PR's comments are read
// once while its UpdatedAt stands, read again when it moves (a new
// comment moves it), and forgotten once the PR is no longer queued.
func TestQueuedCommentsCachedByUpdatedAt(t *testing.T) {
	cfg := testCfg()
	app, w := newApp(cfg)
	queued := &model.PR{Repo: infra, Number: 3544, Title: "queued thing", Labels: labelled("window:queued"), HeadRefOid: "h1",
		UpdatedAt: at("2026-10-21T16:31:00Z")}
	queued.Commits.Nodes = append(queued.Commits.Nodes, struct {
		Commit model.Commit `json:"commit"`
	}{model.Commit{CommittedDate: at("2026-10-21T16:00:00Z")}})
	app.Fake.Comments = map[model.Ident][]model.Comment{queued.Ident(): {digestA, markerComment(night, false, "2026-10-21T16:31:00Z", bot)}}
	prs := []*model.PR{queued}
	for range 3 {
		st, warns, _ := w.Refresh(app.Context(), app.Fake, cfg.Reviews.Repos, prs, nil)
		w.Annotate(prs, nil, st)
		info := InfoOf(queued)
		if len(warns) != 0 || info == nil || info.Marker == nil || info.Marker.Night != night || info.Stack != "staging/15-canary" {
			t.Fatalf("annotation from reused comments: %+v %v", info, warns)
		}
	}
	if n := app.Fake.Reads["comments"]; n != 1 {
		t.Fatalf("three refreshes of an unchanged PR read its comments %d times", n)
	}
	// a new comment: the PR's UpdatedAt moves, the comments are read again
	queued.UpdatedAt = at("2026-10-21T17:00:00Z")
	if _, _, err := w.Refresh(app.Context(), app.Fake, cfg.Reviews.Repos, prs, nil); err != nil || app.Fake.Reads["comments"] != 2 {
		t.Fatalf("moved UpdatedAt: %d reads, %v", app.Fake.Reads["comments"], err)
	}
	// no longer queued: its entry goes
	if _, _, err := w.Refresh(app.Context(), app.Fake, cfg.Reviews.Repos, nil, nil); err != nil {
		t.Fatal(err)
	}
	w.commentsMu.Lock()
	n := len(w.comments)
	w.commentsMu.Unlock()
	if n != 0 {
		t.Errorf("%d PRs' comments kept after the queue emptied", n)
	}
}
