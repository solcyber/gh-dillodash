package releasepr

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

func limitErr() error {
	return &ghapi.Error{Status: 403, Message: "secondary rate limit", RetryAt: time.Now().Add(time.Minute)}
}

func prNumbers(prs []*model.PR) []int {
	var out []int
	for _, p := range prs {
		out = append(out, p.Number)
	}
	return out
}

// TestLeaseRateLimitKeepsTheReleases: a rate limit on the lease read
// backs the refresh off but shows the last good rows, never a blank
// releases section.
func TestLeaseRateLimitKeepsTheReleases(t *testing.T) {
	w, app, first := sinceWF(t, []*model.PR{cutRelease(44, utc(1, 0))}, [2]string{"treeA", "treeB"})
	if len(first.Releases) != 1 || len(first.Stages) != 1 {
		t.Fatalf("fixture: %d releases, %d stages", len(first.Releases), len(first.Stages))
	}
	w.cfg.LeaseLabel = "release-lease"
	w.leaseRepo = infra
	app.Fake.Fail = map[string]error{"labelled": limitErr()}
	s, warns, err := w.Refresh(context.Background(), app.Fake, nil, nil, nil)
	if !ghapi.IsRateLimit(err) {
		t.Fatalf("the rate limit backs the refresh off: %v", err)
	}
	st := s.(*State)
	if got := prNumbers(st.Releases); len(got) != 1 || got[0] != 44 || len(st.Stages) != 1 {
		t.Fatalf("the last good rows stand: releases %v, %d stages", got, len(st.Stages))
	}
	if w := strings.Join(warns, "; "); !strings.Contains(w, "release leases:") || !strings.Contains(w, "showing the last good data") {
		t.Errorf("the warning says what it shows: %q", w)
	}
}

// TestStageRateLimitKeepsTheRepo: a rate limit on one repo's stage read
// keeps that repo's rows (with its last stage row) instead of returning
// a state cut short at that repo.
func TestStageRateLimitKeepsTheRepo(t *testing.T) {
	w, app, first := fixture(t, true)
	want := prNumbers(first.Releases)
	app.Fake.Fail["compare"] = limitErr()
	s, warns, err := w.Refresh(context.Background(), app.Fake, nil, nil, nil)
	if !ghapi.IsRateLimit(err) {
		t.Fatalf("the rate limit backs the refresh off: %v", err)
	}
	st := s.(*State)
	if got := prNumbers(st.Releases); len(got) != len(want) {
		t.Fatalf("every release stays listed: got %v, want %v", got, want)
	}
	if len(st.Stages) != 1 || st.Stages[0].Repo != portal {
		t.Errorf("the repo keeps its last stage row: %+v", st.Stages)
	}
	// the deploys past the limit are not read: they say so, by count
	if w := strings.Join(warns, "; "); !strings.Contains(w, "web-portal stage:") || !strings.Contains(w, "release deploys:") || !strings.Contains(w, "(1 show their last read)") {
		t.Errorf("the refused read and the unread deploys are said: %q", w)
	}
}

// TestDeployRateLimitShowsTheLastDeploy: a rate limit on a merged
// release's deploy read shows its last deploy state (not none), and
// one warning says so.
func TestDeployRateLimitShowsTheLastDeploy(t *testing.T) {
	w, app, first := fixture(t, true)
	var before deploys.State
	for _, p := range first.Releases {
		if p.State == "MERGED" && MergeSHA(p) == mergedSHA {
			before, _ = p.Get(ExtDeploy).(deploys.State)
		}
	}
	if before.SHA == "" {
		t.Fatal("fixture: the merged release has a deploy state")
	}
	app.Fake.Fail["workflow_runs"] = limitErr()
	s, warns, err := w.Refresh(context.Background(), app.Fake, nil, nil, nil)
	if !ghapi.IsRateLimit(err) {
		t.Fatalf("the rate limit backs the refresh off: %v", err)
	}
	found := false
	for _, p := range s.(*State).Releases {
		if p.State == "MERGED" && MergeSHA(p) == mergedSHA {
			found = true
			if got, _ := p.Get(ExtDeploy).(deploys.State); got.SHA != before.SHA || got.Phase != before.Phase {
				t.Errorf("the last deploy state stands: %+v, was %+v", got, before)
			}
		}
	}
	if !found {
		t.Fatal("the merged release stays listed")
	}
	n := 0
	for _, w := range warns {
		if strings.Contains(w, "rate limit") {
			n++
		}
	}
	if n != 1 || !strings.Contains(strings.Join(warns, "; "), "release deploys: ") || !strings.Contains(strings.Join(warns, "; "), "1 show their last read") {
		t.Errorf("one warning for the limit: %v", warns)
	}
}
