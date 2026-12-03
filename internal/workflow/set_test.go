package workflow

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
)

type stub struct {
	Base
	name  string
	order int
	kinds map[string]RowKind
	keys  []Key
	label string
	state State
}

func (s *stub) Name() string                 { return s.name }
func (s *stub) Order() int                   { return s.order }
func (s *stub) RowKinds() map[string]RowKind { return s.kinds }
func (s *stub) Keys() []Key                  { return s.keys }
func (s *stub) Classify(pr *model.PR, _ *model.PR, _ string, _ bool) *Classification {
	if s.label == "" {
		return nil
	}
	return &Classification{Label: s.label, Style: "chip.await", NeedsYou: true}
}
func (s *stub) Refresh(context.Context, ghapi.Client, []model.Repo, []*model.PR, []*model.Issue) (State, []string, error) {
	return s.state, []string{s.name + " warn"}, nil
}
func (s *stub) Sections(App, []string, string) []Row {
	return []Row{{Kind: "header", Item: s.name}}
}
func (s *stub) LegendRows() [][]text.Seg { return [][]text.Seg{{text.S(s.name, "text")}} }

func TestSetOrderAndMerge(t *testing.T) {
	a := &stub{name: "b", order: 30, keys: []Key{{View: "list", Ch: "W", Label: "window"}}}
	b := &stub{name: "a", order: 20, label: "applied, needs review", kinds: map[string]RowKind{"queued": {}}}
	s, err := NewSet(nil, a, b)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Names(); strings.Join(got, ",") != "a,b" {
		t.Errorf("order = %v", got)
	}
	if c := s.Classify(&model.PR{}, nil, "alice", false); c == nil || c.Label != "applied, needs review" {
		t.Errorf("classify = %+v", c)
	}
	if secs := s.Sections(nil, nil, ""); len(secs) != 2 || secs[0].Item != "a" {
		t.Errorf("sections = %+v", secs)
	}
	if k, ok := s.Key("list", "W"); !ok || k.Label != "window" {
		t.Errorf("key = %+v %v", k, ok)
	}
	if _, ok := s.Key("detail", "W"); ok {
		t.Error("w should not be bound in the detail view")
	}
	if s.Get("a") != b || s.Get("zzz") != nil {
		t.Error("Get")
	}
	states, warns, err := s.RefreshAll(context.Background(), nil, nil, nil, nil)
	if len(states) != 2 || len(warns) != 2 || warns[0] != "a warn" || err != nil {
		t.Errorf("refresh: %v %v %v", states, warns, err)
	}
	if rows := s.LegendRows(); len(rows) != 2 {
		t.Errorf("legend rows = %d", len(rows))
	}
}

func TestSetRejectsConflicts(t *testing.T) {
	if _, err := NewSet(nil, &stub{name: "x", kinds: map[string]RowKind{"pr": {}}}); err == nil {
		t.Error("core row kind should be rejected")
	}
	if _, err := NewSet(nil, &stub{name: "x", kinds: map[string]RowKind{"k": {}}}, &stub{name: "y", kinds: map[string]RowKind{"k": {}}}); err == nil {
		t.Error("duplicate row kind should be rejected")
	}
	if _, err := NewSet(nil, &stub{name: "x", keys: []Key{{View: "detail", Ch: "A"}}}); err == nil {
		t.Error("core key should be rejected")
	}
	if _, err := NewSet(nil, &stub{name: "x", keys: []Key{{View: "list", Ch: "W"}}}, &stub{name: "y", keys: []Key{{View: "list", Ch: "W"}}}); err == nil {
		t.Error("duplicate key should be rejected")
	}
}

func TestEmptySet(t *testing.T) {
	var s *Set
	if !s.Empty() || s.Claims(Row{}) || s.Classify(nil, nil, "", false) != nil || s.MergeBlock(nil, "") != "" {
		t.Error("nil set should be inert")
	}
	e, _ := NewSet(nil)
	if !e.Empty() || len(e.Keys("list")) != 0 || len(e.RowKinds()) != 0 {
		t.Error("empty set should be inert")
	}
}

type ciState struct{ prs []*model.PR }

func (s *ciState) CIPRs() []*model.PR { return s.prs }

type deployStub struct{ stub }

func (deployStub) ProvidesDeploys() bool { return true }

func TestCIPRsAndProvidesDeploys(t *testing.T) {
	a := &stub{name: "a"}
	b := &stub{name: "b", state: &ciState{prs: []*model.PR{{Number: 1}, {Number: 2}}}}
	s, err := NewSet(nil, a, b)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]State{"a": nil, "b": b.state, "zzz": (*ciState)(nil)}
	if got := s.CIPRs(states); len(got) != 2 {
		t.Errorf("CIPRs = %d", len(got))
	}
	var none *Set
	if none.CIPRs(states) != nil || none.ProvidesDeploys() {
		t.Error("a nil set contributes nothing")
	}
	if s.ProvidesDeploys() {
		t.Error("plain stubs provide no deploys")
	}
	d, err := NewSet(nil, &deployStub{stub{name: "d"}})
	if err != nil {
		t.Fatal(err)
	}
	if !d.ProvidesDeploys() {
		t.Error("a DeployProvider turns the D key on")
	}
}

// pollStub is a workflow with something in flight.
type pollStub struct {
	stub
	live    bool
	every   time.Duration
	patch   any
	err     error
	polls   int
	applied []any
}

func (p *pollStub) PollEvery() time.Duration { return p.every }
func (p *pollStub) Live(App) bool            { return p.live }
func (p *pollStub) Poll(context.Context, ghapi.Client) (any, error) {
	p.polls++
	return p.patch, p.err
}
func (p *pollStub) ApplyPoll(_ App, patch any) { p.applied = append(p.applied, patch) }

// TestPollersAggregate: the set polls at the shortest live cadence, 0
// when nothing is live; PollAll polls the pollers it is given, and a
// rate limit from one skips none of the others; ApplyPolls hands each
// its own.
func TestPollersAggregate(t *testing.T) {
	a := &pollStub{stub: stub{name: "a", order: 10}, live: true, every: 30 * time.Second, patch: "pa"}
	b := &pollStub{stub: stub{name: "b", order: 20}, live: false, every: 5 * time.Second, patch: "pb"}
	c := &stub{name: "c", order: 30}
	s, err := NewSet(nil, a, b, c)
	if err != nil {
		t.Fatal(err)
	}
	if d := s.PollEvery(nil); d != 30*time.Second {
		t.Errorf("only live pollers count: %v", d)
	}
	b.live = true
	if d := s.PollEvery(nil); d != 5*time.Second {
		t.Errorf("shortest live cadence: %v", d)
	}
	a.live, b.live = false, false
	if d := s.PollEvery(nil); d != 0 {
		t.Errorf("idle: %v", d)
	}
	patches, err := s.PollAll(context.Background(), nil, []string{"a", "b"})
	if err != nil || len(patches) != 2 || patches["a"] != "pa" || patches["b"] != "pb" || a.polls != 1 || b.polls != 1 {
		t.Fatalf("PollAll: %v %v", patches, err)
	}
	s.ApplyPolls(nil, patches)
	if len(a.applied) != 1 || a.applied[0] != "pa" || len(b.applied) != 1 || b.applied[0] != "pb" {
		t.Errorf("applied: %v %v", a.applied, b.applied)
	}
	a.err = &ghapi.Error{Status: 403, Message: "rate limited", RetryAt: time.Now().Add(time.Minute)}
	patches, err = s.PollAll(context.Background(), nil, []string{"a", "b"})
	if !ghapi.IsRateLimit(err) || len(patches) != 2 || patches["a"] != "pa" || b.polls != 2 {
		t.Errorf("a rate limit skips no other poller: %v %v b.polls=%d", patches, err, b.polls)
	}
	if s.LiveRow(nil, Row{Kind: "x"}) {
		t.Error("an unknown kind is not live")
	}
	live := &stub{name: "d", order: 40, kinds: map[string]RowKind{"hot": {Live: func(App, Row) bool { return true }}}}
	s, _ = NewSet(nil, live)
	if !s.LiveRow(nil, Row{Kind: "hot"}) {
		t.Error("RowKind.Live")
	}
}

// timed is a workflow whose Refresh reports when it ran and what list
// it was handed; free makes it ListFree.
type timed struct {
	Base
	name      string
	free      bool
	started   chan struct{}
	release   chan struct{} // nil: return at once
	ended     chan struct{} // closed when Refresh returns (nil: none)
	err       error
	gotPRs    int
	annotated *[]string
}

func (w *timed) Name() string   { return w.name }
func (w *timed) ListFree() bool { return w.free }
func (w *timed) Refresh(ctx context.Context, _ ghapi.Client, _ []model.Repo, prs []*model.PR, _ []*model.Issue) (State, []string, error) {
	w.gotPRs = len(prs)
	if w.ended != nil {
		defer close(w.ended)
	}
	close(w.started)
	if w.release != nil {
		select {
		case <-w.release:
		case <-ctx.Done():
			return w.name + " canceled", nil, nil
		}
	}
	return w.name + " state", []string{w.name + " warn"}, w.err
}
func (w *timed) Annotate([]*model.PR, []*model.Issue, State) {
	*w.annotated = append(*w.annotated, w.name)
}

// TestRefreshingStartsListFreeFirst: Start sets off only the list-free
// workflows (they never see the list); Finish runs the rest with the
// list, side by side, and annotates in workflow order.
func TestRefreshingStartsListFreeFirst(t *testing.T) {
	var annotated []string
	free := &timed{name: "a", free: true, started: make(chan struct{}), release: make(chan struct{}), annotated: &annotated}
	late := &timed{name: "b", started: make(chan struct{}), annotated: &annotated}
	s, err := NewSet(nil, free, late)
	if err != nil {
		t.Fatal(err)
	}
	r := s.Start(context.Background(), nil, nil)
	select {
	case <-free.started:
	case <-time.After(2 * time.Second):
		t.Fatal("the list-free workflow did not start before Finish")
	}
	select {
	case <-late.started:
		t.Fatal("a workflow that reads the list started before it was read")
	default:
	}
	go func() { <-late.started; close(free.release) }() // b runs while a still waits
	prs := []*model.PR{{Number: 1}, {Number: 2}}
	states, warns, err := r.Finish(prs, nil)
	if err != nil || states["a"] != "a state" || states["b"] != "b state" || len(warns) != 2 || warns[0] != "a warn" {
		t.Fatalf("states %v warns %v err %v", states, warns, err)
	}
	if free.gotPRs != 0 || late.gotPRs != 2 {
		t.Errorf("list handed: free %d late %d", free.gotPRs, late.gotPRs)
	}
	if strings.Join(annotated, ",") != "a,b" {
		t.Errorf("annotate order %v", annotated)
	}
}

// TestRefreshingRateLimit: the first rate limit is returned and cancels
// the others; a workflow that ended after it gives no state, as one the
// old serial loop skipped.
func TestRefreshingRateLimit(t *testing.T) {
	var annotated []string
	limit := &ghapi.Error{Status: 403, Message: "API rate limit exceeded", RetryAt: time.Now().Add(time.Minute)}
	slow := &timed{name: "a", free: true, started: make(chan struct{}), release: make(chan struct{}), annotated: &annotated}
	walled := &timed{name: "b", started: make(chan struct{}), err: limit, annotated: &annotated}
	s, err := NewSet(nil, slow, walled)
	if err != nil {
		t.Fatal(err)
	}
	states, _, err := s.Start(context.Background(), nil, nil).Finish(nil, nil)
	if !ghapi.IsRateLimit(err) {
		t.Fatalf("err %v", err)
	}
	if _, ok := states["a"]; ok {
		t.Errorf("the canceled workflow kept a state: %v", states)
	}
	if states["b"] != "b state" {
		t.Errorf("the walled workflow's state is lost: %v", states)
	}
}

// TestRefreshingAbort: Abort cancels the list-free workflows and waits
// for them, so no Refresh outlives its refresh.
func TestRefreshingAbort(t *testing.T) {
	var annotated []string
	w := &timed{name: "a", free: true, started: make(chan struct{}), release: make(chan struct{}), annotated: &annotated}
	s, err := NewSet(nil, w)
	if err != nil {
		t.Fatal(err)
	}
	r := s.Start(context.Background(), nil, nil)
	<-w.started
	done := make(chan struct{})
	go func() { r.Abort(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Abort did not end the running workflow")
	}
	if len(annotated) != 0 {
		t.Errorf("an aborted refresh annotated: %v", annotated)
	}
}

// panicky is a workflow whose Refresh panics.
type panicky struct{ Base }

func (panicky) Name() string { return "boom" }
func (panicky) Refresh(context.Context, ghapi.Client, []model.Repo, []*model.PR, []*model.Issue) (State, []string, error) {
	panic("a bug in a workflow")
}

// TestRefreshingPanicIsAWarning: a workflow whose Refresh panics (on its
// own goroutine, which the refresh worker's recover never sees) fails
// alone: no state, a warning naming it, and the others land as usual.
func TestRefreshingPanicIsAWarning(t *testing.T) {
	var annotated []string
	ok := &timed{name: "a", started: make(chan struct{}), annotated: &annotated}
	s, err := NewSet(nil, panicky{}, ok)
	if err != nil {
		t.Fatal(err)
	}
	states, warns, err := s.Start(context.Background(), nil, nil).Finish(nil, nil)
	if err != nil {
		t.Fatalf("a panic is not a rate limit: err %v", err)
	}
	if _, has := states["boom"]; has {
		t.Errorf("the panicked workflow has a state: %v", states)
	}
	if states["a"] != "a state" {
		t.Errorf("the other workflow lost its state: %v", states)
	}
	if len(warns) == 0 || !strings.Contains(warns[0], "boom refresh failed: panic:") {
		t.Errorf("warns %q", warns)
	}
}

// TestRefreshingOtherErrorIsAWarning: only a rate limit is returned (it
// sets the back-off); any other error is a warning, so it can never
// hide a later workflow's rate limit.
func TestRefreshingOtherErrorIsAWarning(t *testing.T) {
	var annotated []string
	limit := &ghapi.Error{Status: 403, Message: "API rate limit exceeded", RetryAt: time.Now().Add(time.Minute)}
	broken := &timed{name: "a", started: make(chan struct{}), err: errors.New("bad gateway"), annotated: &annotated}
	walled := &timed{name: "b", started: make(chan struct{}), err: limit, annotated: &annotated}
	s, err := NewSet(nil, broken, walled)
	if err != nil {
		t.Fatal(err)
	}
	// the error ends first (so it is not "late" and is weighed), then
	// the limit: the limit is still what Finish returns
	broken.ended, walled.release = make(chan struct{}), make(chan struct{})
	go func() {
		<-broken.ended
		// Refresh returning is not the run ending: its goroutine still
		// notes whether a limit came first; give it ample time
		time.Sleep(100 * time.Millisecond)
		close(walled.release)
	}()
	_, warns, err := s.Start(context.Background(), nil, nil).Finish(nil, nil)
	if !ghapi.IsRateLimit(err) {
		t.Fatalf("the rate limit was hidden: err %v", err)
	}
	if !strings.Contains(strings.Join(warns, "; "), "a: bad gateway") {
		t.Errorf("the other error is not a warning: %q", warns)
	}
}
