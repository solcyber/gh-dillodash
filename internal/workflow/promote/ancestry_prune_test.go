package promote

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestAncestryKeptWhileAsked: a whole-tier promotion's ancestry answer
// is kept while its PRs are in view (asked once), and dropped once they
// leave the lookback.
func TestAncestryKeptWhileAsked(t *testing.T) {
	w, app := newWF(t)
	feat := merged(201, "dev", "feat/a", "a", "d201", 5)
	whole := open(301, "stage", "dev", "Promote dev to stage", "devhead", 1)
	app.Fake.Promote = map[model.Repo]ghapi.PromoteSet{web: {FirstMerged: []*model.PR{feat}, StageOpen: []*model.PR{whole}}}
	app.Fake.Ancestors = map[string]bool{"d201..devhead": true}
	refresh(t, w, app)
	refresh(t, w, app)
	if n := app.Fake.Reads["is_ancestor"]; n != 1 {
		t.Errorf("is_ancestor reads = %d, want 1 (kept)", n)
	}
	if len(w.ancestry) != 1 {
		t.Fatalf("ancestry %v", w.ancestry)
	}
	app.Fake.Promote = map[model.Repo]ghapi.PromoteSet{}
	w.Flush() // a whole read: the PRs are gone
	refresh(t, w, app)
	if len(w.ancestry) != 0 {
		t.Errorf("ancestry of PRs no longer in view: %v", w.ancestry)
	}
}
