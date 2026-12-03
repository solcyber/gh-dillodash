package promote

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
	"github.com/solcyber/gh-dillodash/internal/workflow/wftest"
)

var api = model.Repo{Owner: "acme", Name: "api"}

// twoRepoWF is the workflow over web and api, each with a first-tier
// change; the clock is the test's to move.
func twoRepoWF(t *testing.T) (*Workflow, *wftest.App, *time.Time) {
	t.Helper()
	cur := now
	old := clock.Now
	clock.Now = func() time.Time { return cur }
	t.Cleanup(func() { clock.Now = old })
	cfg := config.Default()
	pc := config.DefaultPromote()
	pc.Repos = []model.Repo{web, api}
	cfg.Promote = pc
	app := wftest.New(cfg, "alice", web)
	workflow.ResetMembershipCache()
	onAPI := merged(501, "dev", "feat/b", "b", "d501", 5)
	onAPI.Repo = api
	app.Fake.Promote = map[model.Repo]ghapi.PromoteSet{
		web: {FirstMerged: []*model.PR{merged(201, "dev", "feat/a", "a", "d201", 3)}},
		api: {FirstMerged: []*model.PR{onAPI}},
	}
	return New(pc), app, &cur
}

func asked(app *wftest.App) []ghapi.PromoteQuery {
	out := app.Fake.PromoteAsked
	app.Fake.PromoteAsked = nil
	return out
}

// TestRefreshSearchesEachTierOnce: one refresh is four searches (three
// tiers merged, staging open), each across every repo; the next one
// asks only for what merged since the last search, less the overlap,
// and still reads the open PRs whole.
func TestRefreshSearchesEachTierOnce(t *testing.T) {
	w, app, cur := twoRepoWF(t)
	refresh(t, w, app)
	qs := asked(app)
	if len(qs) != 4 || app.Fake.Reads["promote_prs"] != 4 {
		t.Fatalf("%d searches, want 4: %+v", len(qs), qs)
	}
	kinds := map[string]string{}
	for _, q := range qs {
		if !reflect.DeepEqual(q.Repos, []model.Repo{web, api}) || q.Exact {
			t.Errorf("first search %+v: want both repos, whole", q)
		}
		kinds[q.Kind] = q.Base
	}
	if !reflect.DeepEqual(kinds, map[string]string{"first": "dev", "stage": "stage", "prod": "main", "open": "stage"}) {
		t.Errorf("searches %v", kinds)
	}
	if got := numbers(state(app).Changes()); !reflect.DeepEqual(got, []int{201, 501}) {
		t.Fatalf("changes %v", got)
	}
	first := *cur
	*cur = cur.Add(5 * time.Minute)
	refresh(t, w, app)
	for _, q := range asked(app) {
		switch {
		case q.Open:
			if q.Exact {
				t.Errorf("open search %+v is not whole", q)
			}
		case !q.Exact || !q.Since.Equal(first.Add(-mergedOverlap)):
			t.Errorf("%s search since %v exact %v, want %v", q.Kind, q.Since, q.Exact, first.Add(-mergedOverlap))
		}
	}
	if got := numbers(state(app).Changes()); !reflect.DeepEqual(got, []int{201, 501}) {
		t.Errorf("changes after a search since the last one %v: the kept PRs went", got)
	}
}

// TestRefreshAddsWhatMergedAndDropsWhatAged: a PR merged since the last
// search joins the kept ones; one merged before the lookback's day goes.
func TestRefreshAddsWhatMergedAndDropsWhatAged(t *testing.T) {
	w, app, cur := twoRepoWF(t)
	refresh(t, w, app)
	*cur = cur.Add(10 * time.Minute)
	set := app.Fake.Promote[web]
	fresh := merged(202, "dev", "feat/c", "c", "d202", 0)
	mergedAt := cur.Add(-time.Minute)
	fresh.MergedAt = &mergedAt
	set.FirstMerged = append(set.FirstMerged, fresh)
	app.Fake.Promote[web] = set
	refresh(t, w, app)
	if got := numbers(state(app).Changes()); !slices.Contains(got, 202) || !slices.Contains(got, 201) {
		t.Fatalf("changes %v, want the new #202 beside the kept #201", got)
	}
	// #501 merged five hours before now: past a lookback that ends after it
	*cur = now.AddDate(0, 0, w.cfg.LookbackDays).Add(24 * time.Hour)
	refresh(t, w, app)
	if got := numbers(state(app).Changes()); slices.Contains(got, 501) || slices.Contains(got, 201) {
		t.Errorf("changes %v: the PRs past the lookback stay", got)
	}
}

// TestRefreshReadsWholeAfterFlushAndHourly: r (Flush) reads the merged
// PRs whole on the next refresh, and so does a refresh an hour after
// the last whole read.
func TestRefreshReadsWholeAfterFlushAndHourly(t *testing.T) {
	w, app, cur := twoRepoWF(t)
	refresh(t, w, app)
	asked(app)
	exact := func() int {
		n := 0
		for _, q := range asked(app) {
			if q.Exact {
				n++
			}
		}
		return n
	}
	*cur = cur.Add(time.Minute)
	refresh(t, w, app)
	if n := exact(); n != 3 {
		t.Fatalf("%d searches since the last, want 3", n)
	}
	w.Flush()
	refresh(t, w, app)
	if n := exact(); n != 0 {
		t.Errorf("after Flush: %d searches since the last, want a whole read", n)
	}
	*cur = cur.Add(mergedWhole)
	refresh(t, w, app)
	if n := exact(); n != 0 {
		t.Errorf("an hour on: %d searches since the last, want a whole read", n)
	}
}

// TestRefreshReadsCutShortReposOneByOne: a repo a search of several
// repos cut short is read again on its own (only that one), and every
// repo's PRs land.
func TestRefreshReadsCutShortReposOneByOne(t *testing.T) {
	w, app, _ := twoRepoWF(t)
	set := app.Fake.Promote[api]
	more := merged(502, "dev", "feat/c", "c", "d502", 4)
	more.Repo = api
	set.FirstMerged = append(set.FirstMerged, more)
	app.Fake.Promote[api] = set
	app.Fake.PromoteCap = 1
	refresh(t, w, app)
	var one [][]model.Repo
	for _, q := range asked(app) {
		if len(q.Repos) == 1 && q.Kind == "first" {
			one = append(one, q.Repos)
		}
	}
	if !reflect.DeepEqual(one, [][]model.Repo{{api}}) {
		t.Errorf("one-repo first-tier searches %v, want api's alone", one)
	}
	if got := numbers(state(app).Changes()); !reflect.DeepEqual(got, []int{201, 501, 502}) {
		t.Errorf("changes %v", got)
	}
}

// TestRefreshFailedSearchKeepsEveryRepo: a search that fails leaves
// every repo its last rows, with a warning each, and the next refresh
// reads whole again.
func TestRefreshFailedSearchKeepsEveryRepo(t *testing.T) {
	w, app, cur := twoRepoWF(t)
	refresh(t, w, app)
	asked(app)
	app.Fake.Fail = map[string]error{"promote_prs": errors.New("HTTP 502")}
	*cur = cur.Add(time.Hour + time.Minute)
	warns := refresh(t, w, app)
	if len(warns) != 2 {
		t.Errorf("warns %v, want one per repo", warns)
	}
	if got := numbers(state(app).Changes()); !reflect.DeepEqual(got, []int{201, 501}) {
		t.Errorf("changes %v: the last rows went", got)
	}
	asked(app)
	app.Fake.Fail = nil
	*cur = cur.Add(time.Minute)
	refresh(t, w, app)
	for _, q := range asked(app) {
		if q.Exact {
			t.Errorf("after a failed whole read: %+v searched since the last", q)
		}
	}
}
