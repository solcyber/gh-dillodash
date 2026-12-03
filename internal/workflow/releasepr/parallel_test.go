package releasepr

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// holdUntil holds op until the other ops have each been read once (or
// a second passes), and reports whether they all came first.
func holdUntil(t *testing.T, f interface{ Mutate(func()) }, reads func() map[string]int, op string, others ...string) (hook func(string), ok func() bool) {
	t.Helper()
	var mu sync.Mutex
	all := false
	return func(o string) {
			if o != op {
				return
			}
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) {
				seen := true
				f.Mutate(func() {
					r := reads()
					for _, x := range others {
						seen = seen && r[x] > 0
					}
				})
				if seen {
					mu.Lock()
					all = true
					mu.Unlock()
					return
				}
				time.Sleep(time.Millisecond)
			}
		}, func() bool {
			mu.Lock()
			defer mu.Unlock()
			return all
		}
}

// TestLeaseReadBesideTheReleases: the lease issue is read while the
// release query is still out.
func TestLeaseReadBesideTheReleases(t *testing.T) {
	w, app, _ := sinceWF(t, nil, [2]string{"treeA", "treeB"})
	w.cfg.LeaseLabel = "release-lease"
	w.leaseRepo = infra
	app.Fake.Labelled = map[model.Repo]map[string][]*model.Issue{infra: {"release-lease": {{Repo: infra, Number: 31, State: "OPEN", Body: leaseBody}}}}
	hook, ok := holdUntil(t, app.Fake, func() map[string]int { return app.Fake.Reads }, "releases", "labelled")
	app.Fake.BeforeOp = hook
	s, _, err := w.Refresh(context.Background(), app.Fake, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !ok() {
		t.Error("the lease was not read while the releases were out")
	}
	if st := s.(*State); st.LeaseHolder(portal) != "late" {
		t.Errorf("the lease did not land: %q", st.LeaseHolder(portal))
	}
}

// TestStageRowReadsSideBySide: a repo's stage row reads its tags while
// its compare is still out.
func TestStageRowReadsSideBySide(t *testing.T) {
	w, app := newWF(t, false)
	app.Fake.Releases = map[model.Repo]ghapi.ReleaseRepo{portal: {PRs: []*model.PR{makeRelease(relOpts{number: 44, head: "c1"})}, ProdOid: "m", StageOid: "s"}}
	app.Fake.Compares = map[string]ghapi.CompareResult{"main...stage": {AheadBy: 4, Commits: stageCommits()}}
	app.Fake.Tags = map[model.Repo][]string{portal: {"go/610", "hold/611"}}
	hook, ok := holdUntil(t, app.Fake, func() map[string]int { return app.Fake.Reads }, "compare", "tags")
	app.Fake.BeforeOp = hook
	s, _, err := w.Refresh(context.Background(), app.Fake, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !ok() {
		t.Error("the tags were not read while the compare was out")
	}
	if st := s.(*State); len(st.Stages) != 1 || st.Stages[0].Units == nil || st.Stages[0].Units.Go != 1 || st.Stages[0].Units.Hold != 1 {
		t.Errorf("stage rows %+v", st.Stages)
	}
}
