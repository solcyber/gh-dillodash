package workflow

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
)

// Set is the enabled workflows, in order; it fans every hook out and owns
// the merge rules (first non-nil wins for classify/approve/merge, concat
// for sections/keys/patterns, duplicates are startup errors).
type Set struct {
	Items []Workflow
	ctx   *Context
	kinds map[string]RowKind
	keys  []Key
	// polled is each poller's last read (its poll's start, or the
	// refresh that read it again), on the UI's clock
	pollMu sync.Mutex
	polled map[string]time.Time
}

// Load builds every registered workflow the config enables.
func Load(cfg *config.Config, repos []model.Repo) (*Set, error) {
	ctx := &Context{Config: cfg, Repos: repos, byName: map[string]Workflow{}}
	names := make([]string, 0, len(Registry))
	for n := range Registry {
		names = append(names, n)
	}
	sort.Strings(names)
	var items []Workflow
	// two passes so cross-workflow lookups see every enabled workflow
	for _, n := range names {
		w, err := Registry[n](ctx)
		if err != nil {
			return nil, fmt.Errorf("workflow %s: %w", n, err)
		}
		if w != nil {
			items = append(items, w)
			ctx.byName[w.Name()] = w
		}
	}
	return NewSet(ctx, items...)
}

// NewSet assembles a set from explicit workflows (tests).
func NewSet(ctx *Context, items ...Workflow) (*Set, error) {
	if ctx == nil {
		ctx = &Context{byName: map[string]Workflow{}}
	}
	if ctx.byName == nil {
		ctx.byName = map[string]Workflow{}
	}
	for _, w := range items {
		ctx.byName[w.Name()] = w
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Order() < items[j].Order() })
	s := &Set{Items: items, ctx: ctx, kinds: map[string]RowKind{}}
	seenKey := map[string]string{}
	for _, w := range items {
		for k, rk := range w.RowKinds() {
			if _, dup := s.kinds[k]; dup || k == "pr" || k == "issue" || k == "header" {
				return nil, fmt.Errorf("workflow %s: row kind %q already defined", w.Name(), k)
			}
			s.kinds[k] = rk
		}
		for _, k := range w.Keys() {
			id := k.View + ":" + k.Ch
			if owner, dup := seenKey[id]; dup {
				return nil, fmt.Errorf("workflow %s: key %q in %s view already bound by %s", w.Name(), k.Ch, k.View, owner)
			}
			if coreKeys[k.View+":"+k.Ch] {
				return nil, fmt.Errorf("workflow %s: key %q in %s view is a core key", w.Name(), k.Ch, k.View)
			}
			seenKey[id] = w.Name()
			s.keys = append(s.keys, k)
		}
	}
	sort.SliceStable(s.keys, func(i, j int) bool { return s.keys[i].Priority < s.keys[j].Priority })
	return s, nil
}

// coreKeys are bound by the dashboard itself and may not be taken: the
// ui package's key table, view:key (a test keeps the two equal).
var coreKeys = map[string]bool{
	// Shift acts, lowercase looks: the dashboard's own keys per view
	"list:/": true, "list::": true, "list:D": true, "list:G": true, "list:N": true, "list:U": true, "list:X": true, "list:d": true, "list:g": true, "list:j": true, "list:k": true, "list:l": true, "list:n": true, "list:o": true, "list:q": true, "list:r": true, "list:s": true, "list:u": true, "list:w": true, "list:x": true, "list:y": true,
	"detail:/": true, "detail:A": true, "detail:C": true, "detail:D": true, "detail:G": true, "detail:H": true, "detail:L": true, "detail:M": true, "detail:N": true, "detail:T": true, "detail:U": true, "detail:X": true, "detail:f": true, "detail:g": true, "detail:h": true, "detail:j": true, "detail:k": true, "detail:m": true, "detail:n": true, "detail:o": true, "detail:q": true, "detail:r": true, "detail:u": true, "detail:v": true, "detail:w": true, "detail:x": true, "detail:y": true,
	"issue:/": true, "issue:C": true, "issue:G": true, "issue:H": true, "issue:L": true, "issue:N": true, "issue:S": true, "issue:T": true, "issue:U": true, "issue:Z": true, "issue:g": true, "issue:h": true, "issue:j": true, "issue:k": true, "issue:m": true, "issue:n": true, "issue:o": true, "issue:q": true, "issue:r": true, "issue:w": true, "issue:y": true,
	"any::": true, "any:?": true, "any:e": true, "any:w": true, "any:z": true,
}

// CoreKeyIDs lists the view:key pairs the dashboard reserves, sorted;
// the ui package's tests keep it equal to its key table.
func CoreKeyIDs() []string {
	out := make([]string, 0, len(coreKeys))
	for k := range coreKeys {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Get returns an enabled workflow by name, or nil.
func (s *Set) Get(name string) Workflow {
	if s == nil {
		return nil
	}
	return s.ctx.byName[name]
}

// Names lists the enabled workflows.
func (s *Set) Names() []string {
	var out []string
	for _, w := range s.Items {
		out = append(out, w.Name())
	}
	return out
}

// Empty reports no workflows.
func (s *Set) Empty() bool { return s == nil || len(s.Items) == 0 }

// ListFree is a workflow whose Refresh reads neither the listed PRs
// nor the issues (it reads its own repos): the refresh starts it beside
// the list reads instead of after them.
type ListFree interface{ ListFree() bool }

// Prefetcher is a workflow whose Refresh reads the list but can send
// some of its reads before the list lands: Start calls Prefetch beside
// the list reads, and the workflow's Refresh, after the list, uses what
// it read. Prefetch must not block (it starts its own goroutines) and
// must recover their panics; a Refresh that never comes (the list
// failed) leaves its reads unused.
type Prefetcher interface {
	Prefetch(ctx context.Context, gh ghapi.Client, repos []model.Repo)
}

// Refreshing is a set refresh in flight: Start set off the list-free
// workflows, Finish runs the rest and gathers everything.
type Refreshing struct {
	s      *Set
	ctx    context.Context
	cancel context.CancelFunc
	gh     ghapi.Client
	repos  []model.Repo
	runs   []*wfRun // by Items index; nil until started
	// continued: Continue set off the workflows that read the list
	continued bool
	// limited is set by the first workflow to meet a rate limit: the
	// others are canceled, and a workflow that ends after it gives no
	// state (it would only show the wall), as one skipped would
	limited atomic.Bool
}

type wfRun struct {
	done  chan struct{}
	st    State
	warns []string
	err   error
	late  bool  // ended after another workflow met a rate limit
	panic error // Refresh panicked: no state, the last one stays
}

// Recover turns a panic on a refresh goroutine into *err, so one bad
// read fails its own refresh (a warning on screen) instead of ending
// the program: Go recovers a panic only on the goroutine that raised
// it, and the refresh worker's own recover never sees these. Defer it
// directly: defer workflow.Recover(&err).
func Recover(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("panic: %v", p)
	}
}

// Start sets off the list-free workflows (ListFree) and the early reads
// of the others (Prefetcher); the others wait for Finish, which needs
// the list.
func (s *Set) Start(ctx context.Context, gh ghapi.Client, repos []model.Repo) *Refreshing {
	r := &Refreshing{s: s, gh: gh, repos: repos}
	r.ctx, r.cancel = context.WithCancel(ctx)
	if s == nil {
		return r
	}
	r.runs = make([]*wfRun, len(s.Items))
	for i, w := range s.Items {
		if lf, ok := w.(ListFree); ok && lf.ListFree() {
			r.runs[i] = r.start(w, nil, nil)
		} else if pf, ok := w.(Prefetcher); ok {
			pf.Prefetch(ghapi.WithSource(r.ctx, w.Name()), gh, repos)
		}
	}
	return r
}

func (r *Refreshing) start(w Workflow, prs []*model.PR, issues []*model.Issue) *wfRun {
	run := &wfRun{done: make(chan struct{})}
	go func() {
		defer close(run.done)
		func() {
			defer Recover(&run.panic)
			run.st, run.warns, run.err = w.Refresh(ghapi.WithSource(r.ctx, w.Name()), r.gh, r.repos, prs, issues)
		}()
		if ghapi.IsRateLimit(run.err) {
			if r.limited.CompareAndSwap(false, true) {
				r.cancel()
				return
			}
		}
		run.late = r.limited.Load()
	}()
	return run
}

// Abort ends a refresh that will not reach Finish (the list failed):
// the started workflows are canceled and waited for, so the next
// refresh never runs a workflow's Refresh beside a stale one.
func (r *Refreshing) Abort() {
	r.cancel()
	for _, run := range r.runs {
		if run != nil {
			<-run.done
		}
	}
}

// Continue sets off the workflows Start left, which read the list (side
// by side). Finish calls it when nothing did; it runs once.
func (r *Refreshing) Continue(prs []*model.PR, issues []*model.Issue) {
	if r.s == nil || r.continued {
		return
	}
	r.continued = true
	for i, w := range r.s.Items {
		if r.runs[i] == nil {
			r.runs[i] = r.start(w, prs, issues)
		}
	}
}

// Await waits for one started workflow's Refresh and returns its state,
// before Finish annotates anything: ok is false when Finish gives it
// none (not enabled or not started, it panicked, or it ended after
// another workflow met a rate limit). The refresh reads a workflow's
// own PRs' CI with it, as soon as that workflow is done.
func (r *Refreshing) Await(name string) (State, bool) {
	if r.s == nil {
		return nil, false
	}
	for i, w := range r.s.Items {
		if w.Name() != name || r.runs[i] == nil {
			continue
		}
		run := r.runs[i]
		<-run.done
		if run.panic != nil || (run.late && !ghapi.IsRateLimit(run.err)) {
			return nil, false // Finish gives it no state either
		}
		return run.st, true
	}
	return nil, false
}

// Finish runs the workflows Start left (side by side, with the list)
// unless Continue did, waits for all of them, and annotates in workflow order, one at a time
// (Annotate writes the PRs' Ext maps). States are keyed by name; the
// first rate limit met is returned, and a workflow that ended after it
// has no state (the last one stays on screen). A workflow that panicked
// or failed otherwise has its error among the warnings, never returned:
// only a rate limit changes what the refresh does next.
func (r *Refreshing) Finish(prs []*model.PR, issues []*model.Issue) (map[string]State, []string, error) {
	defer r.cancel()
	states := map[string]State{}
	if r.s == nil {
		return states, nil, nil
	}
	r.Continue(prs, issues)
	var warns []string
	var limit error
	for i, w := range r.s.Items {
		run := r.runs[i]
		<-run.done
		if run.panic != nil {
			warns = append(warns, fmt.Sprintf("%s refresh failed: %v", w.Name(), run.panic))
			continue
		}
		if run.late && !ghapi.IsRateLimit(run.err) {
			continue
		}
		states[w.Name()] = run.st
		warns = append(warns, run.warns...)
		w.Annotate(prs, issues, run.st)
		switch {
		case run.err == nil:
		case ghapi.IsRateLimit(run.err):
			if limit == nil {
				limit = run.err
			}
		default:
			warns = append(warns, fmt.Sprintf("%s: %v", w.Name(), run.err))
		}
	}
	return states, warns, limit
}

// RefreshAll runs every workflow's Refresh side by side (Start, then
// Finish): states keyed by name, the first rate limit returned.
func (s *Set) RefreshAll(ctx context.Context, gh ghapi.Client, repos []model.Repo, prs []*model.PR, issues []*model.Issue) (map[string]State, []string, error) {
	return s.Start(ctx, gh, repos).Finish(prs, issues)
}

// CIPRs collects the PRs the workflow states contribute to the core's CI
// pass (CIProvider), in workflow order.
func (s *Set) CIPRs(states map[string]State) []*model.PR {
	if s == nil {
		return nil
	}
	var out []*model.PR
	for _, w := range s.Items {
		if p, ok := states[w.Name()].(CIProvider); ok && p != nil {
			out = append(out, p.CIPRs()...)
		}
	}
	return out
}

// ProvidesDeploys reports whether any workflow lists merged PRs whose
// deployments D approves (the list key bar shows D then).
func (s *Set) ProvidesDeploys() bool {
	if s == nil {
		return false
	}
	for _, w := range s.Items {
		if p, ok := w.(DeployProvider); ok && p.ProvidesDeploys() {
			return true
		}
	}
	return false
}

// Flush tells every Flusher that a manual refresh wants settled caches
// read again.
func (s *Set) Flush() {
	if s == nil {
		return
	}
	for _, w := range s.Items {
		if f, ok := w.(Flusher); ok {
			f.Flush()
		}
	}
}

// PollEvery is the shortest poll cadence among the workflows with
// something live, or 0 when nothing is in flight (no poll goroutine).
func (s *Set) PollEvery(app App) time.Duration {
	if s == nil {
		return 0
	}
	var d time.Duration
	for _, w := range s.Items {
		p, ok := w.(Poller)
		if !ok || !p.Live(app) {
			continue
		}
		if e := p.PollEvery(); e > 0 && (d == 0 || e < d) {
			d = e
		}
	}
	return d
}

// pollSlack lets a poller due a moment from now go with the ones due
// now, rather than wake the dashboard again for it alone.
const pollSlack = time.Second

// NextPoll is how long until the first live poller is due: its own
// cadence (stretched by every: the dashboard's attention and budget)
// after its last read, never less than zero; ok is false when nothing
// is live. UI goroutine.
func (s *Set) NextPoll(app App, now time.Time, every func(time.Duration) time.Duration) (time.Duration, bool) {
	if s == nil {
		return 0, false
	}
	s.pollMu.Lock()
	defer s.pollMu.Unlock()
	var next time.Duration
	ok := false
	for _, w := range s.Items {
		p, isP := w.(Poller)
		if !isP || !p.Live(app) {
			continue
		}
		e := every(p.PollEvery())
		if e <= 0 {
			continue
		}
		d := max(s.polled[w.Name()].Add(e).Sub(now), 0)
		if !ok || d < next {
			next, ok = d, true
		}
	}
	return next, ok
}

// DuePollers is the live pollers due at now (within pollSlack), in
// order, each marked read at now. UI goroutine.
func (s *Set) DuePollers(app App, now time.Time, every func(time.Duration) time.Duration) []string {
	if s == nil {
		return nil
	}
	s.pollMu.Lock()
	defer s.pollMu.Unlock()
	var out []string
	for _, w := range s.Items {
		p, isP := w.(Poller)
		if !isP || !p.Live(app) {
			continue
		}
		e := every(p.PollEvery())
		if e <= 0 || s.polled[w.Name()].Add(e).After(now.Add(pollSlack)) {
			continue
		}
		if s.polled == nil {
			s.polled = map[string]time.Time{}
		}
		s.polled[w.Name()] = now
		out = append(out, w.Name())
	}
	return out
}

// Polled marks every poller read at now: a refresh re-derived what
// they watch. UI goroutine.
func (s *Set) Polled(now time.Time) {
	if s == nil {
		return
	}
	s.pollMu.Lock()
	defer s.pollMu.Unlock()
	if s.polled == nil {
		s.polled = map[string]time.Time{}
	}
	for _, w := range s.Items {
		if _, ok := w.(Poller); ok {
			s.polled[w.Name()] = now
		}
	}
}

// PollAll runs the named pollers' Poll side by side (worker goroutine);
// patches keyed by name. One poller's error never skips another: every
// patch comes back, and the error returned is the first rate limit
// (which pauses polling and refreshing alike), else the first other
// failure (a poller that panicked).
func (s *Set) PollAll(ctx context.Context, gh ghapi.Client, names []string) (map[string]any, error) {
	out := map[string]any{}
	if s == nil || len(names) == 0 {
		return out, nil
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	type result struct {
		name  string
		patch any
		err   error
	}
	var results []*result
	var wg sync.WaitGroup
	for _, w := range s.Items {
		p, ok := w.(Poller)
		if !ok || !want[w.Name()] {
			continue
		}
		r := &result{name: w.Name()}
		results = append(results, r)
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() {
				if v := recover(); v != nil {
					r.err = fmt.Errorf("poll failed: %v", v)
				}
			}()
			r.patch, r.err = p.Poll(ghapi.WithSource(ctx, r.name), gh)
		}()
	}
	wg.Wait()
	var limit, other error
	for _, r := range results {
		if r.patch != nil {
			out[r.name] = r.patch
		}
		switch {
		case r.err == nil:
		case ghapi.IsRateLimit(r.err):
			if limit == nil {
				limit = r.err
			}
		case other == nil:
			other = r.err
		}
	}
	if limit != nil {
		return out, limit
	}
	return out, other
}

// ApplyPolls hands each poller its patch on the UI goroutine.
func (s *Set) ApplyPolls(app App, patches map[string]any) {
	if s == nil {
		return
	}
	for _, w := range s.Items {
		if p, ok := w.(Poller); ok {
			if patch, ok := patches[w.Name()]; ok {
				p.ApplyPoll(app, patch)
			}
		}
	}
}

// LiveRow reports whether the row's kind says it changes between
// refreshes (RowKind.Live).
func (s *Set) LiveRow(app App, row Row) bool {
	if s == nil {
		return false
	}
	rk, ok := s.kinds[row.Kind]
	return ok && rk.Live != nil && rk.Live(app, row)
}

// ApplyAll hands each workflow its state on the UI goroutine.
func (s *Set) ApplyAll(app App, states map[string]State) {
	if s == nil {
		return
	}
	for _, w := range s.Items {
		w.Apply(app, states[w.Name()])
	}
	for _, w := range s.Items {
		w.AfterApply(app)
	}
}

// Claims reports whether any workflow takes the row out of the core
// sections.
func (s *Set) Claims(row Row) bool {
	if s == nil {
		return false
	}
	for _, w := range s.Items {
		if w.Claims(row) {
			return true
		}
	}
	return false
}

// Classify returns the first workflow classification, or nil.
func (s *Set) Classify(pr, listed *model.PR, me string, localApproved bool) *Classification {
	if s == nil {
		return nil
	}
	for _, w := range s.Items {
		if c := w.Classify(pr, listed, me, localApproved); c != nil {
			return c
		}
	}
	return nil
}

// ChipNote is the first workflow's second chip for the PR (ChipNoter),
// "" when none adds one.
func (s *Set) ChipNote(pr, listed *model.PR) (label, style string) {
	if s == nil || pr == nil {
		return "", ""
	}
	for _, w := range s.Items {
		if n, ok := w.(ChipNoter); ok {
			if label, style := n.ChipNote(pr, listed); label != "" {
				return label, style
			}
		}
	}
	return "", ""
}

// SearchText concatenates every workflow's search text for the row.
func (s *Set) SearchText(row Row) string {
	if s == nil {
		return ""
	}
	var parts []string
	for _, w := range s.Items {
		if t := w.SearchText(row); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// BotLogins merges every workflow's bot logins (lower-cased).
func (s *Set) BotLogins() []string {
	if s == nil {
		return nil
	}
	var out []string
	for _, w := range s.Items {
		for _, l := range w.BotLogins() {
			out = append(out, strings.ToLower(l))
		}
	}
	return out
}

// ChipStyles merges chip label -> style maps.
func (s *Set) ChipStyles() map[string]string {
	out := map[string]string{}
	if s == nil {
		return out
	}
	for _, w := range s.Items {
		for k, v := range w.ChipStyles() {
			out[k] = v
		}
	}
	return out
}

// NeedsYou merges the labels counted as "need you".
func (s *Set) NeedsYou() map[string]bool {
	out := map[string]bool{}
	if s == nil {
		return out
	}
	for _, w := range s.Items {
		for _, l := range w.NeedsYou() {
			out[l] = true
		}
	}
	return out
}

// Sections concatenates every workflow's list sections, in order.
func (s *Set) Sections(app App, terms []string, me string) []Row {
	if s == nil {
		return nil
	}
	var out []Row
	for _, w := range s.Items {
		out = append(out, w.Sections(app, terms, me)...)
	}
	return out
}

// RowKinds is the merged map of workflow row kinds.
func (s *Set) RowKinds() map[string]RowKind {
	if s == nil {
		return map[string]RowKind{}
	}
	return s.kinds
}

// HeaderExtra returns the first workflow's extra for a header row.
func (s *Set) HeaderExtra(app App, row Row, w int) ([]text.Seg, []text.Seg) {
	if s == nil {
		return nil, nil
	}
	for _, wf := range s.Items {
		if c, segs := wf.HeaderExtra(app, row, w); len(c) > 0 || len(segs) > 0 {
			return c, segs
		}
	}
	return nil, nil
}

// SummarySegs concatenates summary chips, a separator between workflows.
func (s *Set) SummarySegs(app App) []text.Seg {
	if s == nil {
		return nil
	}
	var out []text.Seg
	for _, w := range s.Items {
		segs := w.SummarySegs(app)
		if len(segs) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, text.S("  "+glyphs.G("sep")+"  ", "rule"))
		}
		out = append(out, segs...)
	}
	return out
}

// SummarySegsWithoutTurns is SummarySegs less the workflows whose rows
// say whose turn they are (RowKind.Turn): the core's turn counts speak
// for those, in one vocabulary.
func (s *Set) SummarySegsWithoutTurns(app App) []text.Seg {
	if s == nil {
		return nil
	}
	var out []text.Seg
	for _, w := range s.Items {
		turns := false
		for _, rk := range w.RowKinds() {
			if rk.Turn != nil {
				turns = true
				break
			}
		}
		if turns {
			continue
		}
		segs := w.SummarySegs(app)
		if len(segs) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, text.S("  "+glyphs.G("sep")+"  ", "rule"))
		}
		out = append(out, segs...)
	}
	return out
}

// EnrichDetail runs every workflow's detail enrichment.
func (s *Set) EnrichDetail(ctx context.Context, gh ghapi.Client, pr, listed *model.PR) {
	if s == nil {
		return
	}
	for _, w := range s.Items {
		w.EnrichDetail(ctx, gh, pr, listed)
	}
}

// DetailCards concatenates detail cards.
func (s *Set) DetailCards(app App, pr, listed *model.PR, width int) []text.Line {
	if s == nil {
		return nil
	}
	var out []text.Line
	for _, w := range s.Items {
		out = append(out, w.DetailCards(app, pr, listed, width)...)
	}
	return out
}

// ReleaseShaper is a workflow that owns release PRs: one it calls
// release-shaped goes to it before any other workflow (a release PR
// whose thread quotes a plan digest is still a release).
type ReleaseShaper interface {
	ReleaseShaped(pr *model.PR) bool
}

// RepoProvider is a workflow that reads repos beyond the review repos
// (the release repos), so goto can open their PRs too.
type RepoProvider interface {
	ExtraRepos() []model.Repo
}

// ExtraRepos is every workflow's extra repos, in workflow order.
func (s *Set) ExtraRepos() []model.Repo {
	if s == nil {
		return nil
	}
	var out []model.Repo
	for _, w := range s.Items {
		if p, ok := w.(RepoProvider); ok {
			out = append(out, p.ExtraRepos()...)
		}
	}
	return out
}

// ReleaseShaped reports whether a workflow owns pr as a release PR.
func (s *Set) ReleaseShaped(pr *model.PR) bool {
	return s.releaseOwner(pr) != nil
}

func (s *Set) releaseOwner(pr *model.PR) Workflow {
	if s == nil || pr == nil {
		return nil
	}
	for _, w := range s.Items {
		if r, ok := w.(ReleaseShaper); ok && r.ReleaseShaped(pr) {
			return w
		}
	}
	return nil
}

// Approve lets the first workflow that handles the PR approve it; a
// release PR's owner goes first.
func (s *Set) Approve(app App, pr, listed *model.PR) bool {
	if s == nil {
		return false
	}
	if w := s.releaseOwner(pr); w != nil && w.Approve(app, pr, listed) {
		return true
	}
	if w := s.releaseOwner(listed); w != nil && w.Approve(app, pr, listed) {
		return true
	}
	for _, w := range s.Items {
		if w.Approve(app, pr, listed) {
			return true
		}
	}
	return false
}

// MergeBlock returns the first reason a merge is refused, or "".
func (s *Set) MergeBlock(pr *model.PR, me string) string {
	if s == nil {
		return ""
	}
	for _, w := range s.Items {
		if r := w.MergeBlock(pr, me); r != "" {
			return r
		}
	}
	return ""
}

// MergeConfirm lets a workflow run the merge confirmation; handled false
// means the core asks its own question.
func (s *Set) MergeConfirm(app App, pr *model.PR) (bool, bool) {
	if s == nil {
		return false, false
	}
	for _, w := range s.Items {
		if ok, handled := w.MergeConfirm(app, pr); handled {
			return ok, true
		}
	}
	return false, false
}

// DeployTarget returns the first workflow's deploy target from the list.
func (s *Set) DeployTarget(app App) *model.PR {
	if s == nil {
		return nil
	}
	for _, w := range s.Items {
		if pr := w.DeployTarget(app); pr != nil {
			return pr
		}
	}
	return nil
}

// DeployRow lets the first workflow that handles the list row approve
// its deployments (RowDeployer); false lets D go on to DeployTarget.
func (s *Set) DeployRow(app App, row Row) bool {
	if s == nil {
		return false
	}
	for _, w := range s.Items {
		if d, ok := w.(RowDeployer); ok && d.DeployRow(app, row) {
			return true
		}
	}
	return false
}

// RunTargets is every workflow's runs for the selection or the open
// item (RunProvider), in workflow order.
func (s *Set) RunTargets(app App) []RunTarget {
	if s == nil {
		return nil
	}
	var out []RunTarget
	for _, w := range s.Items {
		if p, ok := w.(RunProvider); ok {
			out = append(out, p.RunTargets(app)...)
		}
	}
	return out
}

// DeployComment returns the first workflow's deployment comment, or "".
func (s *Set) DeployComment(pr *model.PR, sha string) string {
	if s == nil {
		return ""
	}
	for _, w := range s.Items {
		if c := w.DeployComment(pr, sha); c != "" {
			return c
		}
	}
	return ""
}

// Keys lists the workflow keys for a view ("any" keys included).
func (s *Set) Keys(view string) []Key {
	if s == nil {
		return nil
	}
	var out []Key
	for _, k := range s.keys {
		if k.View == view || k.View == "any" {
			out = append(out, k)
		}
	}
	return out
}

// ApproveOffer is what A does on the focus by the first workflow that
// takes it over, "" when none does (a plain review).
func (s *Set) ApproveOffer(f Focus) string {
	if s == nil {
		return ""
	}
	for _, w := range s.Items {
		if o, ok := w.(ApproveOfferer); ok {
			if label, ok := o.ApproveOffer(f); ok {
				return label
			}
		}
	}
	return ""
}

// Key finds a binding for a key in a view.
func (s *Set) Key(view, ch string) (Key, bool) {
	for _, k := range s.Keys(view) {
		if k.Ch == ch {
			return k, true
		}
	}
	return Key{}, false
}

// HelpRows concatenates help rows.
func (s *Set) HelpRows() [][2]string {
	if s == nil {
		return nil
	}
	var out [][2]string
	for _, w := range s.Items {
		out = append(out, w.HelpRows()...)
	}
	return out
}

// LegendRows concatenates legend rows.
func (s *Set) LegendRows() [][]text.Seg {
	if s == nil {
		return nil
	}
	var out [][]text.Seg
	for _, w := range s.Items {
		out = append(out, w.LegendRows()...)
	}
	return out
}

// InlinePatterns concatenates markdown inline patterns.
func (s *Set) InlinePatterns() []InlinePattern {
	if s == nil {
		return nil
	}
	var out []InlinePattern
	for _, w := range s.Items {
		out = append(out, w.InlinePatterns()...)
	}
	return out
}

// LineRenderer returns the first workflow's rendering of a line, or nil.
func (s *Set) LineRenderer(line string, width int) []text.Line {
	if s == nil {
		return nil
	}
	for _, w := range s.Items {
		if ls := w.LineRenderer(line, width); ls != nil {
			return ls
		}
	}
	return nil
}

// CodeLineSegs returns the first workflow's coloring of a code line.
func (s *Set) CodeLineSegs(line, lang string) []text.Seg {
	if s == nil {
		return nil
	}
	for _, w := range s.Items {
		if segs := w.CodeLineSegs(line, lang); segs != nil {
			return segs
		}
	}
	return nil
}

// FortressItems lets every workflow place items on the map.
func (s *Set) FortressItems(app App, add func(item any)) {
	if s == nil {
		return
	}
	for _, w := range s.Items {
		w.FortressItems(app, add)
	}
}

// FortressLaneLabel returns the first workflow's label for a lane.
func (s *Set) FortressLaneLabel(repo model.Repo) string {
	if s == nil {
		return ""
	}
	for _, w := range s.Items {
		if l := w.FortressLaneLabel(repo); l != "" {
			return l
		}
	}
	return ""
}

// ExpectRuns tells each RunExpecter the viewer acted.
func (s *Set) ExpectRuns(now time.Time) {
	if s == nil {
		return
	}
	for _, w := range s.Items {
		if e, ok := w.(RunExpecter); ok {
			e.ExpectRuns(now)
		}
	}
}
