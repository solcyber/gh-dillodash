package maintenancewindow

import (
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestCommentsNotKeptWhileThePRSettles: UpdatedAt has whole seconds and
// the conductor posts its marker a moment after the label, so comments
// read right after an update are read again next time; kept ones are
// read again after commentsMaxAge (an edit does not move UpdatedAt).
func TestCommentsNotKeptWhileThePRSettles(t *testing.T) {
	now := time.Date(2026, 10, 21, 20, 0, 0, 0, time.UTC)
	old := clock.Now
	clock.Now = func() time.Time { return now }
	t.Cleanup(func() { clock.Now = old })
	w := &Workflow{}
	p := &model.PR{Repo: model.Repo{Owner: "acme", Name: "infra"}, Number: 7, UpdatedAt: now.Add(-5 * time.Second)}
	if now.Sub(p.UpdatedAt) >= commentsSettle {
		t.Fatal("fixture: the PR must be just updated")
	}
	// what the refresh keeps for a just-updated PR: nothing
	w.keepComments([]*model.PR{p}, nil)
	if _, ok := w.cachedComments(p); ok {
		t.Fatal("comments of a just-updated PR were kept")
	}
	// settled: kept, then read again once commentsMaxAge has passed
	p.UpdatedAt = now.Add(-time.Hour)
	w.keepComments([]*model.PR{p}, map[model.Ident]prComments{p.Ident(): {at: p.UpdatedAt, read: now}})
	if _, ok := w.cachedComments(p); !ok {
		t.Fatal("settled comments were not reused")
	}
	now = now.Add(commentsMaxAge)
	if _, ok := w.cachedComments(p); ok {
		t.Error("comments past commentsMaxAge were reused")
	}
}
