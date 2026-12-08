package workflow

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
)

var fanRepo = model.Repo{Owner: "acme", Name: "infra"}

// rich answers every hook with something that names it, so a test sees
// which workflow a merged answer came from; its optional interfaces are
// switched on per field.
type rich struct {
	Base
	name    string
	order   int
	takes   bool // claims rows, approves, confirms merges, deploys rows
	release bool // owns release-shaped PRs
	calls   *[]string
}

func (w *rich) Name() string { return w.name }
func (w *rich) Order() int   { return w.order }
func (w *rich) note(s string) {
	if w.calls != nil {
		*w.calls = append(*w.calls, w.name+":"+s)
	}
}
func (w *rich) Apply(_ App, st State) { w.note("apply " + stateText(st)) }
func (w *rich) AfterApply(App)        { w.note("after") }
func (w *rich) Claims(Row) bool       { return w.takes }
func (w *rich) SearchText(Row) string { return w.name + "-text" }
func (w *rich) BotLogins() []string   { return []string{strings.ToUpper(w.name) + "-Bot"} }
func (w *rich) ChipStyles() map[string]string {
	return map[string]string{w.name: "chip." + w.name, "shared": w.name}
}
func (w *rich) NeedsYou() []string              { return []string{w.name + " waits"} }
func (w *rich) SummarySegs(App) []text.Seg      { return []text.Seg{text.S(w.name, "chip")} }
func (w *rich) HelpRows() [][2]string           { return [][2]string{{w.name, "help"}} }
func (w *rich) InlinePatterns() []InlinePattern { return []InlinePattern{{}} }
func (w *rich) FortressLaneLabel(model.Repo) string {
	if !w.takes {
		return ""
	}
	return w.name + " lane"
}
func (w *rich) HeaderExtra(App, Row, int) ([]text.Seg, []text.Seg) {
	if !w.takes {
		return nil, nil
	}
	return []text.Seg{text.S(w.name, "chip")}, nil
}
func (w *rich) DetailCards(App, *model.PR, *model.PR, int) []text.Line {
	return []text.Line{{Segs: []text.Seg{text.S(w.name+" card", "text")}}}
}
func (w *rich) EnrichDetail(context.Context, ghapi.Client, *model.PR, *model.PR) { w.note("enrich") }
func (w *rich) Approve(App, *model.PR, *model.PR) bool {
	w.note("approve")
	return w.takes
}
func (w *rich) MergeBlock(*model.PR, string) string {
	if !w.takes {
		return ""
	}
	return w.name + " blocks"
}
func (w *rich) MergeConfirm(App, *model.PR) (bool, bool) { return w.takes, w.takes }
func (w *rich) DeployTarget(App) *model.PR {
	if !w.takes {
		return nil
	}
	return &model.PR{Repo: fanRepo, Number: w.order}
}
func (w *rich) DeployComment(*model.PR, string) string {
	if !w.takes {
		return ""
	}
	return w.name + " deployed"
}
func (w *rich) LineRenderer(string, int) []text.Line {
	if !w.takes {
		return nil
	}
	return []text.Line{{Segs: []text.Seg{text.S(w.name, "text")}}}
}
func (w *rich) CodeLineSegs(string, string) []text.Seg {
	if !w.takes {
		return nil
	}
	return []text.Seg{text.S(w.name, "code")}
}

// the optional interfaces
func (w *rich) ChipNote(*model.PR, *model.PR) (string, string) {
	if !w.takes {
		return "", ""
	}
	return w.name + " note", "chip.note"
}
func (w *rich) ReleaseShaped(pr *model.PR) bool { return w.release && pr != nil && pr.Number == 42 }
func (w *rich) ExtraRepos() []model.Repo {
	return []model.Repo{{Owner: "acme", Name: w.name}}
}
func (w *rich) DeployRow(App, Row) bool { w.note("deploy row"); return w.takes }
func (w *rich) RunTargets(App) []RunTarget {
	return []RunTarget{{Repo: fanRepo, Why: w.name}}
}
func (w *rich) ApproveOffer(Focus) (string, bool) { return w.name + " approves", w.takes }
func (w *rich) ExpectRuns(time.Time)              { w.note("expect") }
func (w *rich) Flush()                            { w.note("flush") }

func stateText(st State) string {
	if s, ok := st.(string); ok {
		return s
	}
	return "<nil>"
}

// fanSet is a plain workflow first (it answers nothing), then two rich
// ones: b takes what it is offered, c only adds.
func fanSet(t *testing.T) (*Set, *[]string) {
	t.Helper()
	calls := &[]string{}
	s, err := NewSet(nil,
		&rich{name: "c", order: 30, calls: calls},
		&rich{name: "b", order: 20, takes: true, release: true, calls: calls},
		&stub{name: "a", order: 10},
	)
	if err != nil {
		t.Fatal(err)
	}
	return s, calls
}

// ApplyAll hands every workflow its own state, all of them before any
// AfterApply: a workflow's AfterApply may read another's applied state.
func TestApplyAll(t *testing.T) {
	s, calls := fanSet(t)
	s.ApplyAll(nil, map[string]State{"b": "b state", "c": "c state"})
	want := []string{"b:apply b state", "c:apply c state", "b:after", "c:after"}
	if !reflect.DeepEqual(*calls, want) {
		t.Errorf("calls %q, want %q", *calls, want)
	}
	*calls = nil
	s.ApplyAll(nil, nil)
	if want := []string{"b:apply <nil>", "c:apply <nil>", "b:after", "c:after"}; !reflect.DeepEqual(*calls, want) {
		t.Errorf("no states: %q", *calls)
	}
	var none *Set
	none.ApplyAll(nil, map[string]State{"b": "x"}) // no panic
}

// The first answer wins where one workflow decides; the answers add up
// where every workflow contributes.
func TestSetMergeRules(t *testing.T) {
	s, calls := fanSet(t)
	pr := &model.PR{Repo: fanRepo, Number: 7}
	row := Row{Kind: "pr", Item: pr}

	if !s.Claims(row) {
		t.Error("b claims the row")
	}
	if l, st := s.ChipNote(pr, nil); l != "b note" || st != "chip.note" {
		t.Errorf("ChipNote = %q %q", l, st)
	}
	if l, _ := s.ChipNote(nil, nil); l != "" {
		t.Error("no PR, no note")
	}
	if got := s.SearchText(row); got != "b-text c-text" {
		t.Errorf("SearchText = %q", got)
	}
	if got := s.BotLogins(); !reflect.DeepEqual(got, []string{"b-bot", "c-bot"}) {
		t.Errorf("BotLogins = %q (lower-cased)", got)
	}
	if got := s.ChipStyles(); got["b"] != "chip.b" || got["c"] != "chip.c" || got["shared"] != "c" {
		t.Errorf("ChipStyles = %v (the later workflow wins a shared label)", got)
	}
	if got := s.NeedsYou(); !got["b waits"] || !got["c waits"] || len(got) != 2 {
		t.Errorf("NeedsYou = %v", got)
	}
	if c, _ := s.HeaderExtra(nil, Row{Kind: "header"}, 80); len(c) != 1 || c[0].Text != "b" {
		t.Errorf("HeaderExtra = %+v", c)
	}
	if got := text.SegsWidth(s.SummarySegs(nil)); got != text.SegsWidth(s.SummarySegsWithoutTurns(nil)) || got == 0 {
		t.Errorf("summary widths: %d", got)
	}
	if got := s.SummarySegs(nil); len(got) != 3 || got[0].Text != "b" || got[1].Style != "rule" || got[2].Text != "c" {
		t.Errorf("SummarySegs = %+v", got)
	}
	if got := s.DetailCards(nil, pr, nil, 80); len(got) != 2 {
		t.Errorf("DetailCards = %d lines", len(got))
	}
	*calls = nil
	s.EnrichDetail(context.Background(), nil, pr, nil)
	if want := []string{"b:enrich", "c:enrich"}; !reflect.DeepEqual(*calls, want) {
		t.Errorf("EnrichDetail reaches every workflow: %q", *calls)
	}
	if got := s.ExtraRepos(); len(got) != 2 || got[0].Name != "b" || got[1].Name != "c" {
		t.Errorf("ExtraRepos = %v", got)
	}
	if r := s.MergeBlock(pr, "alice"); r != "b blocks" {
		t.Errorf("MergeBlock = %q", r)
	}
	if ok, handled := s.MergeConfirm(nil, pr); !ok || !handled {
		t.Errorf("MergeConfirm = %v %v", ok, handled)
	}
	if d := s.DeployTarget(nil); d == nil || d.Number != 20 {
		t.Errorf("DeployTarget = %+v", d)
	}
	if !s.DeployRow(nil, row) {
		t.Error("b deploys the row")
	}
	if got := s.RunTargets(nil); len(got) != 2 || got[0].Why != "b" || got[1].Why != "c" {
		t.Errorf("RunTargets = %+v", got)
	}
	if c := s.DeployComment(pr, "abc"); c != "b deployed" {
		t.Errorf("DeployComment = %q", c)
	}
	if o := s.ApproveOffer(Focus{View: "list"}); o != "b approves" {
		t.Errorf("ApproveOffer = %q", o)
	}
	if got := s.HelpRows(); len(got) != 2 || got[0][0] != "b" {
		t.Errorf("HelpRows = %v", got)
	}
	if got := s.InlinePatterns(); len(got) != 2 {
		t.Errorf("InlinePatterns = %d", len(got))
	}
	if got := s.LineRenderer("x", 80); len(got) != 1 || got[0].Segs[0].Text != "b" {
		t.Errorf("LineRenderer = %+v", got)
	}
	if got := s.CodeLineSegs("x", "go"); len(got) != 1 || got[0].Text != "b" {
		t.Errorf("CodeLineSegs = %+v", got)
	}
	if got := s.FortressLaneLabel(fanRepo); got != "b lane" {
		t.Errorf("FortressLaneLabel = %q", got)
	}
	*calls = nil
	s.ExpectRuns(time.Time{})
	s.Flush()
	if want := []string{"b:expect", "c:expect", "b:flush", "c:flush"}; !reflect.DeepEqual(*calls, want) {
		t.Errorf("ExpectRuns and Flush reach every workflow: %q", *calls)
	}
	if s.Get("b") == nil || s.Get("nope") != nil {
		t.Error("Get")
	}
}

// A release-shaped PR goes to the workflow that owns it before any other
// is asked to approve it, whether the PR or its list row is the one
// shaped so.
func TestApproveGoesToTheReleaseOwnerFirst(t *testing.T) {
	calls := &[]string{}
	s, err := NewSet(nil,
		&rich{name: "first", order: 10, takes: true, calls: calls},
		&rich{name: "owner", order: 20, takes: true, release: true, calls: calls},
	)
	if err != nil {
		t.Fatal(err)
	}
	rel, plain := &model.PR{Repo: fanRepo, Number: 42}, &model.PR{Repo: fanRepo, Number: 7}
	if !s.ReleaseShaped(rel) || s.ReleaseShaped(plain) || s.ReleaseShaped(nil) {
		t.Error("ReleaseShaped")
	}
	for _, c := range []struct {
		pr, listed *model.PR
		want       string
	}{{rel, nil, "owner:approve"}, {plain, rel, "owner:approve"}, {plain, nil, "first:approve"}} {
		*calls = nil
		if !s.Approve(nil, c.pr, c.listed) || len(*calls) != 1 || (*calls)[0] != c.want {
			t.Errorf("approve %v/%v: %q, want %q", c.pr, c.listed, *calls, c.want)
		}
	}
	// nobody takes it: every workflow is asked, and it is not approved
	calls2 := &[]string{}
	s2, _ := NewSet(nil, &rich{name: "x", order: 1, calls: calls2}, &rich{name: "y", order: 2, release: true, calls: calls2})
	if s2.Approve(nil, rel, nil) || !reflect.DeepEqual(*calls2, []string{"y:approve", "x:approve", "y:approve"}) {
		t.Errorf("declined: %q", *calls2)
	}
}

// With nothing that answers, every merge gives the zero answer.
func TestSetPlainAnswersNothing(t *testing.T) {
	s, err := NewSet(nil, &stub{name: "a", order: 10})
	if err != nil {
		t.Fatal(err)
	}
	pr := &model.PR{Repo: fanRepo, Number: 7}
	row := Row{Kind: "pr", Item: pr}
	if s.Claims(row) || s.SearchText(row) != "" || len(s.BotLogins()) != 0 || len(s.ChipStyles()) != 0 || len(s.NeedsYou()) != 0 {
		t.Error("plain claims or adds")
	}
	if l, _ := s.ChipNote(pr, nil); l != "" {
		t.Error("ChipNote")
	}
	if c, m := s.HeaderExtra(nil, row, 80); c != nil || m != nil {
		t.Error("HeaderExtra")
	}
	if s.SummarySegs(nil) != nil || s.SummarySegsWithoutTurns(nil) != nil || s.DetailCards(nil, pr, nil, 80) != nil {
		t.Error("summary or cards")
	}
	if s.Approve(nil, pr, nil) || s.MergeBlock(pr, "alice") != "" || s.DeployTarget(nil) != nil || s.DeployRow(nil, row) || s.DeployComment(pr, "x") != "" {
		t.Error("an action")
	}
	if ok, handled := s.MergeConfirm(nil, pr); ok || handled {
		t.Error("MergeConfirm")
	}
	if s.ApproveOffer(Focus{}) != "" || s.LineRenderer("x", 1) != nil || s.CodeLineSegs("x", "go") != nil || s.FortressLaneLabel(fanRepo) != "" {
		t.Error("offer or rendering")
	}
	if s.ExtraRepos() != nil || s.RunTargets(nil) != nil || s.InlinePatterns() != nil || s.HelpRows() != nil {
		t.Error("lists")
	}
}

// A nil set (no workflows configured) answers every hook with nothing.
func TestNilSetAnswersNothing(t *testing.T) {
	var s *Set
	pr := &model.PR{Repo: fanRepo, Number: 7}
	row := Row{Kind: "pr", Item: pr}
	if !s.Empty() || s.Get("a") != nil {
		t.Error("empty")
	}
	if s.Claims(row) || s.Classify(pr, nil, "alice", false) != nil || s.SearchText(row) != "" || s.BotLogins() != nil {
		t.Error("row hooks")
	}
	if len(s.ChipStyles()) != 0 || len(s.NeedsYou()) != 0 || s.Sections(nil, nil, "alice") != nil || len(s.RowKinds()) != 0 {
		t.Error("merged maps")
	}
	if l, _ := s.ChipNote(pr, nil); l != "" {
		t.Error("ChipNote")
	}
	if c, m := s.HeaderExtra(nil, row, 80); c != nil || m != nil {
		t.Error("HeaderExtra")
	}
	if s.SummarySegs(nil) != nil || s.SummarySegsWithoutTurns(nil) != nil || s.DetailCards(nil, pr, nil, 80) != nil {
		t.Error("summary")
	}
	s.EnrichDetail(context.Background(), nil, pr, nil)
	s.ExpectRuns(time.Time{})
	s.Flush()
	if s.ExtraRepos() != nil || s.ReleaseShaped(pr) || s.Approve(nil, pr, nil) || s.MergeBlock(pr, "alice") != "" {
		t.Error("approve or merge")
	}
	if ok, handled := s.MergeConfirm(nil, pr); ok || handled {
		t.Error("MergeConfirm")
	}
	if s.DeployTarget(nil) != nil || s.DeployRow(nil, row) || s.RunTargets(nil) != nil || s.DeployComment(pr, "x") != "" {
		t.Error("deploys")
	}
	if s.Keys("list") != nil || s.ApproveOffer(Focus{}) != "" || s.HelpRows() != nil || s.LegendRows() != nil {
		t.Error("keys")
	}
	if s.InlinePatterns() != nil || s.LineRenderer("x", 1) != nil || s.CodeLineSegs("x", "go") != nil || s.FortressLaneLabel(fanRepo) != "" {
		t.Error("rendering")
	}
	states, warns, err := s.Start(context.Background(), nil, nil).Finish(nil, nil)
	if len(states) != 0 || warns != nil || err != nil {
		t.Errorf("Finish = %v %v %v", states, warns, err)
	}
	r := s.Start(context.Background(), nil, nil)
	if _, ok := r.Await("a"); ok {
		t.Error("Await on a nil set")
	}
	r.Continue(nil, nil)
}

// Await gives a started workflow's state as soon as it is done; nothing
// for one not started, one that panicked, or one that ended after
// another met a rate limit.
func TestAwait(t *testing.T) {
	var annotated []string
	free := &timed{name: "free", free: true, started: make(chan struct{}), annotated: &annotated}
	later := &timed{name: "later", started: make(chan struct{}), annotated: &annotated}
	s, err := NewSet(nil, free, later)
	if err != nil {
		t.Fatal(err)
	}
	r := s.Start(context.Background(), nil, nil)
	if st, ok := r.Await("free"); !ok || st != "free state" {
		t.Errorf("Await(free) = %v %v", st, ok)
	}
	if _, ok := r.Await("later"); ok {
		t.Error("a workflow Start left is not started: nothing to await")
	}
	if _, ok := r.Await("unknown"); ok {
		t.Error("an unknown name")
	}
	if len(annotated) != 0 {
		t.Errorf("Await annotates nothing: %q", annotated)
	}
	r.Finish(nil, nil)

	boom, err := NewSet(nil, panicky{})
	if err != nil {
		t.Fatal(err)
	}
	r = boom.Start(context.Background(), nil, nil)
	r.Continue(nil, nil)
	if _, ok := r.Await("boom"); ok {
		t.Error("a panicked workflow gives no state")
	}

	// b meets the rate limit first; a ends after it and gives no state
	limit := &ghapi.Error{Status: 403, Message: "API rate limit exceeded", RetryAt: time.Now().Add(time.Minute)}
	walled := &timed{name: "b", started: make(chan struct{}), err: limit, annotated: &annotated}
	slow := &timed{name: "a", started: make(chan struct{}), release: make(chan struct{}), annotated: &annotated}
	s, err = NewSet(nil, slow, walled)
	if err != nil {
		t.Fatal(err)
	}
	r = s.Start(context.Background(), nil, nil)
	r.Continue(nil, nil)
	if st, ok := r.Await("b"); !ok || st != "b state" {
		t.Errorf("the limited workflow keeps its state: %v %v", st, ok)
	}
	if _, ok := r.Await("a"); ok {
		t.Error("ended after the limit: no state")
	}
	_, _, err = r.Finish(nil, nil)
	if !ghapi.IsRateLimit(err) {
		t.Errorf("Finish returns the limit: %v", err)
	}
}

// Abort cancels what Start set off and waits for it.
func TestAbortWaitsForTheStarted(t *testing.T) {
	var annotated []string
	free := &timed{name: "free", free: true, started: make(chan struct{}), release: make(chan struct{}), annotated: &annotated}
	s, err := NewSet(nil, free)
	if err != nil {
		t.Fatal(err)
	}
	r := s.Start(context.Background(), nil, nil)
	<-free.started
	r.Abort() // returns only once free saw the cancel
	if st, ok := r.Await("free"); !ok || st != "free canceled" {
		t.Errorf("after Abort: %v %v", st, ok)
	}
}

// A workflow error that is not a rate limit is a warning naming it.
func TestFinishOtherErrorIsAWarning(t *testing.T) {
	var annotated []string
	bad := &timed{name: "a", started: make(chan struct{}), err: errors.New("bad gateway"), annotated: &annotated}
	s, err := NewSet(nil, bad)
	if err != nil {
		t.Fatal(err)
	}
	states, warns, err := s.RefreshAll(context.Background(), nil, nil, nil, nil)
	if err != nil || states["a"] != "a state" || !strings.Contains(strings.Join(warns, "; "), "a: bad gateway") || len(annotated) != 1 {
		t.Errorf("states %v warns %q err %v annotated %q", states, warns, err, annotated)
	}
}
