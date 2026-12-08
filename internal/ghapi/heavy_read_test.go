package ghapi

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestASlotWaitIsNotASlowAnswer: a read that waited for a request slot
// (the others had them all) but that GitHub answered at once is not
// slow, so the repo stays one request.
func TestASlotWaitIsNotASlowAnswer(t *testing.T) {
	ss := newSplitServer(t, 12)
	ss.whole = func(w http.ResponseWriter) { io.WriteString(w, wholeJSON(12)) }
	c := ss.client(t)
	c.slowAfter = 20 * time.Millisecond
	var svc serviceClock
	svc.on(c) // GitHub answers at once: only the slot wait takes time
	for range cap(c.slots) {
		if err := c.acquire(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	go func() {
		time.Sleep(20 * time.Millisecond) // the read queues for a slot
		svc.take(80 * time.Millisecond)   // a wait well past slowAfter
		for range cap(c.slots) {
			c.release()
		}
	}()
	if _, err := c.ListOpen(context.Background(), []model.Repo{infra}); err != nil {
		t.Fatal(err)
	}
	ss.requests()
	if _, err := c.ListOpen(context.Background(), []model.Repo{infra}); err != nil {
		t.Fatal(err)
	}
	if reqs := ss.requests(); len(reqs) != 1 || reqs[0] != "r0" {
		t.Errorf("a queued read is not a heavy repo: %v", reqs)
	}
}

// TestAQueryErrorIsNotSplit: a GraphQL error that would fail the same
// way in parts (a field this server lacks) is returned at once, not
// retried as a light list and rows requests.
func TestAQueryErrorIsNotSplit(t *testing.T) {
	ss := newSplitServer(t, 12)
	ss.whole = func(w http.ResponseWriter) {
		io.WriteString(w, `{"errors":[{"type":"undefinedField","message":"Field 'mergeQueueEntry' doesn't exist on type 'PullRequest'"}]}`)
	}
	out, err := ss.client(t).ListOpen(context.Background(), []model.Repo{infra})
	if err == nil && out[infra].Err == nil {
		t.Fatal("the error is returned")
	}
	if reqs := ss.requests(); len(reqs) != 1 || reqs[0] != "r0" {
		t.Errorf("one request, no split: %v", reqs)
	}
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{&Error{Status: 504, Message: "Gateway Timeout"}, true},
		{&Error{Status: 502, Message: "Bad Gateway"}, true},
		{&Error{Message: "network error: timed out"}, true},
		{&Error{Message: "Something went wrong while executing your query. This may be the result of a timeout"}, true},
		{&Error{Message: "Field 'x' doesn't exist on type 'Repository'"}, false},
		{&Error{Message: "bad response from POST u: unexpected end of JSON input"}, false},
		{&Error{Status: 404, Message: "Not Found"}, false},
		{&Error{Status: 403, Message: "secondary rate limit", RetryAt: time.Now().Add(time.Minute)}, false},
	} {
		if got := tooHeavy(tc.err); got != tc.want {
			t.Errorf("tooHeavy(%v) = %v", tc.err, got)
		}
	}
}

// TestAHeavyRepoIsTriedWholeAgain: half an hour after a repo was found
// heavy, one whole read tries again; a split read in between does not
// restart that clock.
func TestAHeavyRepoIsTriedWholeAgain(t *testing.T) {
	now := time.Date(2026, 10, 28, 4, 0, 0, 0, time.UTC)
	old := clock.Now
	clock.Now = func() time.Time { return now }
	t.Cleanup(func() { clock.Now = old })

	ss := newSplitServer(t, 12)
	ss.whole = badGateway
	c := ss.client(t)
	if _, err := c.ListOpen(context.Background(), []model.Repo{infra}); err != nil {
		t.Fatal(err)
	}
	if !c.isHeavy(infra) {
		t.Fatal("a whole read that timed out marks the repo heavy")
	}
	now = now.Add(20 * time.Minute)
	if _, err := c.ListOpen(context.Background(), []model.Repo{infra}); err != nil {
		t.Fatal(err)
	}
	ss.requests()
	ss.mu.Lock()
	ss.whole = func(w http.ResponseWriter) { io.WriteString(w, wholeJSON(12)) }
	ss.mu.Unlock()
	now = now.Add(15 * time.Minute) // 35m after it was marked, 15m after the last split read
	out, err := c.ListOpen(context.Background(), []model.Repo{infra})
	if err != nil || len(out[infra].PRs) != 12 {
		t.Fatalf("the whole read: %v %+v", err, out[infra])
	}
	if reqs := ss.requests(); len(reqs) != 1 || reqs[0] != "r0" {
		t.Errorf("past heavyFor the repo is read whole again: %v", reqs)
	}
}

// TestCIFallbackInFlightCacheWarns: a run in flight that cannot be read
// again shows its last read, and a warning says so (it may have
// finished since); a settled one stays quiet.
func TestCIFallbackInFlightCacheWarns(t *testing.T) {
	now := time.Now()
	f := &CIFallback{}
	pr := &model.PR{Repo: infra, Number: 9, HeadRefOid: "s9"}
	s := &runsScript{runs: []model.WorkflowRun{run(".github/workflows/plan.yml", "plan", "in_progress", "")}}
	if _, warn, _ := f.Annotate(context.Background(), now, []*model.PR{pr}, s.fetch); warn != "" {
		t.Fatalf("first read: %q", warn)
	}
	s.err = &Error{Status: 502, Message: "Bad Gateway"}
	cl, warn, err := f.Annotate(context.Background(), now, []*model.PR{pr}, s.fetch)
	if err != nil || cl[0].Glyphs != "~" || !strings.Contains(warn, "showing the last read") {
		t.Errorf("in flight, unreadable: %+v %q %v", cl[0], warn, err)
	}

	settled := &model.PR{Repo: infra, Number: 10, HeadRefOid: "s10"}
	s = &runsScript{runs: []model.WorkflowRun{run(".github/workflows/plan.yml", "plan", "completed", "failure")}}
	f.Annotate(context.Background(), now, []*model.PR{settled}, s.fetch)
	s.err = &Error{Status: 502, Message: "Bad Gateway"}
	if cl, warn, _ := f.Annotate(context.Background(), now, []*model.PR{settled}, s.fetch); warn != "" || cl[0].Glyphs != "x" {
		t.Errorf("settled, unreadable: %+v %q", cl[0], warn)
	}
}
