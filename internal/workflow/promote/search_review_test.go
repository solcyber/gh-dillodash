package promote

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestFailingRepoKeepsTheOthersShort: a repo whose own read keeps
// failing is read whole again each refresh, with a warning naming it,
// while the others still ask only what merged since their last search.
func TestFailingRepoKeepsTheOthersShort(t *testing.T) {
	w, app, cur := twoRepoWF(t)
	set := app.Fake.Promote[api]
	more := merged(502, "dev", "feat/c", "c", "d502", 4)
	more.Repo = api
	set.FirstMerged = append(set.FirstMerged, more)
	app.Fake.Promote[api] = set
	app.Fake.PromoteCap = 1 // api is cut short, and read on its own
	app.Fake.PromoteFail = map[model.Repo]error{api: errors.New("HTTP 502")}
	for i := range 3 {
		warns := refresh(t, w, app)
		if !slices.ContainsFunc(warns, func(s string) bool { return strings.HasPrefix(s, "promote: api: ") && strings.Contains(s, "HTTP 502") }) {
			t.Errorf("refresh %d: no warning names api: %v", i, warns)
		}
		qs := asked(app)
		if i == 0 {
			*cur = cur.Add(5 * time.Minute)
			continue
		}
		var webExact, apiWhole bool
		for _, q := range qs {
			if q.Open || q.Kind != "first" {
				continue
			}
			if slices.Equal(q.Repos, []model.Repo{web}) && q.Exact {
				webExact = true
			}
			if slices.Contains(q.Repos, api) && !q.Exact {
				apiWhole = true
			}
			if slices.Contains(q.Repos, web) && !q.Exact {
				t.Errorf("refresh %d: web read whole again: %+v", i, q)
			}
		}
		if !webExact || !apiWhole {
			t.Errorf("refresh %d: web since the last %v, api whole %v", i, webExact, apiWhole)
		}
		*cur = cur.Add(5 * time.Minute)
	}
}

// TestNoteLandsOnItsOwnRepo: two repos of one name under two owners:
// the note of one's own read is that repo's alone.
func TestNoteLandsOnItsOwnRepo(t *testing.T) {
	w, app, _ := twoRepoWF(t)
	other := model.Repo{Owner: "globex", Name: "web"}
	w.cfg.Repos = []model.Repo{web, other}
	a, b := merged(601, "dev", "feat/x", "x", "g601", 3), merged(602, "dev", "feat/y", "y", "g602", 2)
	a.Repo, b.Repo = other, other
	app.Fake.Promote[other] = ghapi.PromoteSet{FirstMerged: []*model.PR{a, b}}
	app.Fake.PromoteCap = 1
	app.Fake.PromoteNotes = map[model.Repo]string{other: "promote: web: showing 200 of 260 PRs"}
	warns := refresh(t, w, app)
	n := 0
	for _, s := range warns {
		if strings.Contains(s, "showing 200 of 260") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the note shows %d times, want once (globex/web's): %v", n, warns)
	}
}

// concurrent counts the one-repo searches in flight at once.
type concurrent struct {
	*fake.Client
	mu       sync.Mutex
	now, max int
}

func (c *concurrent) PromoteSearch(ctx context.Context, q ghapi.PromoteQuery) (ghapi.PromoteFound, error) {
	if len(q.Repos) == 1 {
		c.mu.Lock()
		c.now++
		c.max = max(c.max, c.now)
		c.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		defer func() {
			c.mu.Lock()
			c.now--
			c.mu.Unlock()
		}()
	}
	return c.Client.PromoteSearch(ctx, q)
}

// TestCutShortReposReadSideBySide: the repos a search cut short are
// read on their own side by side, not one after another.
func TestCutShortReposReadSideBySide(t *testing.T) {
	w, app, _ := twoRepoWF(t)
	for _, r := range []model.Repo{web, api} {
		set := app.Fake.Promote[r]
		extra := merged(700, "dev", "feat/z", "z", "z700"+r.Name, 1)
		extra.Repo = r
		set.FirstMerged = append(set.FirstMerged, extra)
		app.Fake.Promote[r] = set
	}
	app.Fake.PromoteCap = 1
	c := &concurrent{Client: app.Fake}
	if _, _, err := w.Refresh(context.Background(), c, app.RepoL, nil, nil); err != nil {
		t.Fatal(err)
	}
	if c.max < 2 {
		t.Errorf("at most %d one-repo reads at once, want both side by side", c.max)
	}
}
