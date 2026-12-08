package maintenancewindow

import (
	"context"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestApplyNilKeepsTheManifests: a refresh that stopped before the
// window finished (a rate limit elsewhere, a cancel) hands Apply nil,
// and the manifests stay on screen.
func TestApplyNilKeepsTheManifests(t *testing.T) {
	app, w := newApp(testCfg())
	w.Apply(app, &State{Manifests: fixtureManifests()})
	before, _ := app.State(Name).(*State)
	posted := &Night{}
	before.Nights = map[string]*Night{"2026-10-21": posted} // as markMine leaves a night it posted on
	w.Apply(app, nil)
	st, _ := app.State(Name).(*State)
	if st != before || len(st.Manifests) != 2 || st.Nights["2026-10-21"] != posted {
		t.Fatalf("the last state stands as it was, nights and all: %+v", st)
	}
}

// TestManifestRateLimitKeepsTheLastState: the window's own rate limit
// returns no state, so Apply keeps the last one rather than an empty one.
func TestManifestRateLimitKeepsTheLastState(t *testing.T) {
	cfg := testCfg()
	app, w := newApp(cfg)
	w.Apply(app, &State{Manifests: fixtureManifests()})
	repo := model.Repo{Owner: "acme", Name: "infra"}
	queued := qpr(3544, []string{"window:queued"}, map[string]any{"night": "2026-10-21", "revertible": true, "queued_at": "2026-10-21T16:31:00Z"}, "staging/x")
	queued.Repo = repo
	app.Fake.Fail["labelled"] = &ghapi.Error{Status: 403, Message: "secondary rate limit", RetryAt: time.Now().Add(time.Minute)}
	s, warns, err := w.Refresh(context.Background(), app.Fake, []model.Repo{repo}, []*model.PR{queued}, nil)
	if !ghapi.IsRateLimit(err) || len(warns) == 0 {
		t.Fatalf("the limit backs off and warns: %v %v", err, warns)
	}
	if s != nil {
		t.Fatalf("no state, so Apply keeps the last: %#v", s)
	}
	w.Apply(app, s)
	if st, _ := app.State(Name).(*State); st == nil || len(st.Manifests) != 2 {
		t.Errorf("the last manifests stand: %+v", st)
	}
}
