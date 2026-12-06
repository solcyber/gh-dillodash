// Package waitingruns lists the Actions runs that wait on an environment
// approval and hang off no PR the dashboard lists: a hand-dispatched
// production deploy, an ops workflow run from main. The core's D finds
// runs only through a merged PR's merge commit, so those stayed invisible
// until someone opened the Actions page.
//
// The workflow adds a "deploys waiting (N)" section with one row per
// run (its workflow, title, branch, who started it, its age and a chip
// per environment), counts the runs in the header summary, and answers D
// on its rows: it approves the environments the viewer is a reviewer of,
// with approval_comment.
package waitingruns

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/keymap"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/scenes"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/theme"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// Name is the workflow's config table and state name.
const Name = "waiting_runs"

// RowRun is the row kind of a waiting run.
const RowRun = "waiting_run"

// releaseName is the release workflow's state name. Its state lists the
// merged releases (through workflow.CIProvider) whose deploys D already
// approves from their own row; this package does not import it.
const releaseName = "release_pr"

// promoteName is the promote workflow's state name: its change rows show
// their tier's deploy, so a run on a change's tier commit is listed there.
const promoteName = "promote"

// Item is one run waiting on environments: where it runs, the run, and
// the environments it waits on (nil when they couldn't be read).
type Item struct {
	Repo    model.Repo
	Run     model.WorkflowRun
	Pending []model.PendingDeployment
	// Left are the environments (by id) automation reviews and still has
	// its grace on ([bots] logins among the reviewers, deploy_auto_grace_secs):
	// nobody's to press yet, the viewer's included.
	Left map[int64]string
}

// Ident is (repo, run id): a run has no number, so its id stands in for
// one. Run ids are far above any PR or issue number, so the two never
// meet; on a 32-bit build the id wraps, which at worst moves the cursor
// between two runs whose ids collide.
func (it *Item) Ident() model.Ident { return model.Ident{Repo: it.Repo, Number: int(it.Run.ID)} }

// Name is the run's workflow name, "?" when GitHub gave none.
func (it *Item) Name() string { return text.OrQ(it.Run.Name) }

// Title is the run's display title (its run-name), else the workflow name.
func (it *Item) Title() string {
	if it.Run.DisplayTitle != "" {
		return it.Run.DisplayTitle
	}
	return it.Name()
}

// Mine is the pending deployments that are the viewer's to approve now:
// the viewer can approve them and automation is not still on them.
func (it *Item) Mine() []model.PendingDeployment {
	var out []model.PendingDeployment
	for _, p := range it.Pending {
		if _, left := it.Left[p.Environment.ID]; p.CurrentUserCanApprove && !left {
			out = append(out, p)
		}
	}
	return out
}

// Waited is how long the run has waited, from its last change (zero
// when GitHub gave no times).
func (it *Item) Waited(now time.Time) time.Duration {
	at := it.Run.UpdatedAt
	if at.IsZero() || it.Run.CreatedAt.After(at) {
		at = it.Run.CreatedAt
	}
	if at.IsZero() {
		return 0
	}
	return now.Sub(at)
}

// Envs is every environment name the run waits on, in order.
func (it *Item) Envs() []string {
	out := make([]string, 0, len(it.Pending))
	for _, p := range it.Pending {
		out = append(out, envName(p))
	}
	return out
}

func envName(p model.PendingDeployment) string { return text.OrQ(p.Environment.Name) }

// where names the run as its row does: repo, workflow and "#412" (the
// run number the Actions page shows), else "run <id>".
func (it *Item) where() string {
	n := it.Num()
	if n == "run" {
		n = fmt.Sprintf("run %d", it.Run.ID)
	}
	return fmt.Sprintf("%s %s %s", it.Repo.Name, text.Ellip(it.Name(), 40), n)
}

// ships is what the run deploys, for a confirm: "main @3f888d2 — the
// run's title", as much of it as GitHub gave.
func (it *Item) ships() string {
	s := it.Trigger()
	if t := it.Run.DisplayTitle; t != "" && t != it.Run.Name {
		if s != "" {
			s += " — "
		}
		s += text.Ellip(t, 60)
	}
	return s
}

// Num is the run's number as the Actions page shows it ("#412"), else
// "run" when GitHub gave none.
func (it *Item) Num() string {
	if it.Run.RunNumber > 0 {
		return fmt.Sprintf("#%d", it.Run.RunNumber)
	}
	return "run"
}

// NumCol is the run's number column: "run 412", never "#412", which
// reads as an issue or a pull request ("infra#412" is one) and is no
// number : goes to. Messages keep GitHub's own "deploy #412" (Num).
func (it *Item) NumCol() string {
	if it.Run.RunNumber > 0 {
		return workflow.RunNum(it.Run.RunNumber)
	}
	return "run"
}

// Trigger is what the run ran on: "stage @3f888d2 (#230)" — the branch,
// the short head SHA, and the PR when GitHub lists one.
func (it *Item) Trigger() string {
	var parts []string
	if it.Run.HeadBranch != "" {
		parts = append(parts, it.Run.HeadBranch)
	}
	if sha := it.Run.HeadSHA; sha != "" {
		parts = append(parts, "@"+sha[:min(7, len(sha))])
	}
	if len(it.Run.PullRequests) > 0 && it.Run.PullRequests[0].Number > 0 {
		parts = append(parts, fmt.Sprintf("(#%d)", it.Run.PullRequests[0].Number))
	}
	return strings.Join(parts, " ")
}

// State is one refresh's waiting runs, oldest first, and the warnings
// the refresh met.
type State struct {
	Items    []*Item
	Warnings []string
}

// Workflow is the waiting runs workflow.
type Workflow struct {
	workflow.Base
	cfg *config.WaitingRunsConfig

	mu     sync.Mutex
	last   *State    // the last state without a rate limit (refresh and poll)
	listed listedSet // the last refresh's listed merge commits, for the poll
	// seen is every run that ever waited this session; active is when
	// one first did, or when the viewer last did something that can set
	// one off (ExpectRuns): the poll runs at poll_secs from then for
	// hotFor, at quietPoll otherwise
	seen   map[int64]bool
	active time.Time

	// discovery (repos = "auto"): its own lock, so a slow discovery never
	// holds the list's
	discMu      sync.Mutex
	disc        discovered
	discovering bool
	// fallback is what a failed discovery reads instead (the review
	// repos); writeAllowed is [github] allowed_repos (nil: every repo)
	fallback     []model.Repo
	writeAllowed func(model.Repo) bool

	// isBot and grace decide when a wait is left to automation (as the
	// release rows do): set from [bots] and deploy_auto_grace_secs
	isBot func(string) bool
	grace time.Duration

	// UI goroutine only: the runs that waited on the viewer at the last
	// apply, so a run that starts waiting on them is said once.
	mine   map[int64]bool
	primed bool
}

var (
	_ workflow.Workflow       = (*Workflow)(nil)
	_ workflow.DeployProvider = (*Workflow)(nil)
	_ workflow.RowDeployer    = (*Workflow)(nil)
	_ workflow.Poller         = (*Workflow)(nil)
)

func init() {
	workflow.Register(Name, func(ctx *workflow.Context) (workflow.Workflow, error) {
		if ctx == nil || ctx.Config == nil || ctx.Config.WaitingRuns == nil {
			return nil, nil
		}
		w := New(ctx.Config.WaitingRuns)
		w.isBot = ctx.Config.Bots.IsBot
		w.fallback = append([]model.Repo(nil), ctx.Config.Reviews.Repos...)
		if len(ctx.Config.GitHub.AllowedRepos) > 0 {
			w.writeAllowed = ctx.Config.GitHub.WriteAllowed
		}
		if rp := ctx.Config.ReleasePR; rp != nil {
			w.grace = deploys.GraceOf(rp.DeployAutoGraceSecs)
		}
		return w, nil
	})
}

// leftToAutomation is the environments of a waiting run that automation
// reviews and still has its grace on: deploys.ComputeWith's rule, so a
// run reads the same here as on a release's row.
func (w *Workflow) leftToAutomation(r model.WorkflowRun, pend []model.PendingDeployment) map[int64]string {
	if w.isBot == nil || len(pend) == 0 {
		return nil
	}
	st := deploys.ComputeWith([]model.WorkflowRun{r}, map[int64][]model.PendingDeployment{r.ID: pend}, clock.Now(), deploys.Options{IsBot: w.isBot, AutoGrace: w.grace})
	var out map[int64]string
	for _, wt := range st.Waits {
		if wt.Left {
			if out == nil {
				out = map[int64]string{}
			}
			out[wt.EnvID] = wt.By
		}
	}
	return out
}

// New builds the workflow from its config.
func New(cfg *config.WaitingRunsConfig) *Workflow { return &Workflow{cfg: cfg} }

// Name is "waiting_runs".
func (w *Workflow) Name() string { return Name }

// Order puts the section between the pull requests and the releases.
func (w *Workflow) Order() int { return 22 }

// Config is the workflow's config.
func (w *Workflow) Config() *config.WaitingRunsConfig { return w.cfg }

// ProvidesDeploys: the rows wait on environment approvals, so the list's
// key bar shows D.
func (w *Workflow) ProvidesDeploys() bool { return true }

// ---- refresh (worker goroutine) ----

// ListFree: the refresh starts Refresh beside the list reads, with no
// list: it then skips the runs the last refresh's list showed, and the
// fresh list is applied when it lands (Annotate).
func (w *Workflow) ListFree() bool { return true }

// Refresh reads every configured repo's waiting runs and the pending
// deployments of each, less the runs prs already show (nil: the last
// refresh's list). A repo or a run that can't be read is a warning; a
// rate limit is returned, with the last good state, so the rows don't
// blink out while GitHub says wait.
func (w *Workflow) Refresh(ctx context.Context, gh ghapi.Client, _ []model.Repo, prs []*model.PR, _ []*model.Issue) (workflow.State, []string, error) {
	w.mu.Lock()
	if prs != nil {
		w.listed = listedSHAs(prs)
	}
	listed := w.listed
	w.mu.Unlock()
	return w.read(ctx, gh, listed)
}

// Annotate keeps this refresh's list once it lands, for the next
// refresh and the polls between: the runs it shows under a merged PR
// need no read of their environments. The rows are filtered against the
// applied list anyway (visible); the state, which the UI may hold
// already, is not touched here.
func (w *Workflow) Annotate(prs []*model.PR, _ []*model.Issue, _ workflow.State) {
	listed := listedSHAs(prs)
	w.mu.Lock()
	w.listed = listed
	w.mu.Unlock()
}

// read is one pass over the repos: the refresh's, and the poll's between
// refreshes (with the listed merge commits the last refresh saw).
func (w *Workflow) read(ctx context.Context, gh ghapi.Client, listed listedSet) (*State, []string, error) {
	st := &State{}
	var warns []string
	limited := func(err error) (*State, []string, error) {
		w.mu.Lock()
		last := w.last
		w.mu.Unlock()
		if last != nil {
			return last, warns, err
		}
		sortItems(st.Items)
		st.Warnings = warns
		return st, warns, err
	}
	repos, note := w.repos(ctx, gh, clock.Now())
	if note != "" {
		warns = append(warns, note)
	}
	// every repo's waiting runs side by side, then every run's pending
	// environments side by side; warnings and items keep repo order
	runsOf := make([][]model.WorkflowRun, len(repos))
	runErrs := make([]error, len(repos))
	var wg sync.WaitGroup
	for i, repo := range repos {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer workflow.Recover(&runErrs[i])
			runsOf[i], runErrs[i] = gh.RepoWaitingRuns(ctx, repo)
		}()
	}
	wg.Wait()
	type want struct {
		repo model.Repo
		run  model.WorkflowRun
		pend []model.PendingDeployment
		err  error
	}
	var wants []*want
	for i, repo := range repos {
		if err := runErrs[i]; err != nil {
			if ghapi.IsRateLimit(err) {
				return limited(err)
			}
			warns = append(warns, fmt.Sprintf("waiting runs in %s: %s%s", repo.Name, err, tokenHint(err, "Actions: Read", repo)))
			continue
		}
		for _, r := range runsOf[i] {
			if r.Status != "" && r.Status != "waiting" {
				continue
			}
			// a push run on a listed PR's merge commit shows under that
			// PR; reading its deployments here would be wasted
			if listed.covers(repo, r) {
				continue
			}
			wants = append(wants, &want{repo: repo, run: r})
		}
	}
	for _, x := range wants {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer workflow.Recover(&x.err)
			x.pend, x.err = gh.PendingDeployments(ctx, x.repo, x.run.ID)
		}()
	}
	wg.Wait()
	for _, x := range wants {
		repo, r, pend, err := x.repo, x.run, x.pend, x.err
		if err != nil {
			if ghapi.IsRateLimit(err) {
				return limited(err)
			}
			// still listed: D reads the environments again anyway
			warns = append(warns, fmt.Sprintf("waiting runs in %s: run %d's environments: %s%s", repo.Name, r.ID, err, tokenHint(err, "Actions: Read", repo)))
		}
		sort.SliceStable(pend, func(i, j int) bool { return envName(pend[i]) < envName(pend[j]) })
		st.Items = append(st.Items, &Item{Repo: repo, Run: r, Pending: pend, Left: w.leftToAutomation(r, pend)})
	}
	sortItems(st.Items)
	st.Warnings = warns
	w.mu.Lock()
	w.last = st
	if w.seen == nil {
		w.seen = map[int64]bool{}
	}
	for _, it := range st.Items {
		if !w.seen[it.Run.ID] {
			w.seen[it.Run.ID] = true
			w.active = clock.Now()
		}
	}
	w.mu.Unlock()
	return st, warns, nil
}

// ---- poll (between refreshes) ----

// PollEvery is poll_secs while a run waits on the viewer, or for hotFor
// after a run started waiting or the viewer acted; quietPoll otherwise:
// most hours nothing waits, and a run waiting on somebody else does not
// need the viewer's dashboard to ask twice a minute.
func (w *Workflow) PollEvery() time.Duration {
	base := time.Duration(w.cfg.PollSecs) * time.Second
	if base <= 0 {
		return 0
	}
	w.mu.Lock()
	hot := w.hot(clock.Now())
	w.mu.Unlock()
	if hot {
		return base
	}
	return max(base, quietPoll)
}

const (
	// quietPoll is the poll's cadence while nothing waits on the viewer
	quietPoll = 2 * time.Minute
	// hotFor is how long the poll stays at poll_secs after a run starts
	// waiting, or after the viewer acts
	hotFor = 15 * time.Minute
)

// hot (mu held): something waits on the viewer, or something just moved.
func (w *Workflow) hot(now time.Time) bool {
	if !w.active.IsZero() && now.Sub(w.active) < hotFor {
		return true
	}
	if w.last != nil {
		for _, it := range w.last.Items {
			if len(it.Mine()) > 0 {
				return true
			}
		}
	}
	return false
}

// ExpectRuns is the viewer acting (a merge, a dispatch, an approval):
// a run may start waiting within minutes, so the poll quickens.
func (w *Workflow) ExpectRuns(now time.Time) {
	w.mu.Lock()
	w.active = now
	w.mu.Unlock()
}

// Live is always true while poll_secs is on: a run can start waiting at
// any moment, and the refresh alone (refresh_secs) is too slow for an
// approval that is usually given within minutes.
func (w *Workflow) Live(workflow.App) bool { return w.cfg.PollSecs > 0 }

// Poll reads the waiting runs again. Its warnings are left to the next
// refresh; only a rate limit comes back as an error.
func (w *Workflow) Poll(ctx context.Context, gh ghapi.Client) (any, error) {
	w.mu.Lock()
	listed := w.listed
	w.mu.Unlock()
	st, _, err := w.read(ctx, gh, listed)
	if err != nil {
		return nil, err
	}
	return st, nil
}

// ApplyPoll lands a poll's state like a refresh's.
func (w *Workflow) ApplyPoll(app workflow.App, patch any) {
	if st, ok := patch.(*State); ok && st != nil {
		w.Apply(app, st)
	}
}

// sortItems puts the run waiting longest first.
func sortItems(items []*Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Run, items[j].Run
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.ID < b.ID
	})
}

// tokenHint names the permission a 403 points at.
func tokenHint(err error, perm string, repo model.Repo) string {
	if e, ok := ghapi.AsError(err); (ok && e.Status == 403) || strings.Contains(err.Error(), "not accessible by personal access token") {
		return fmt.Sprintf(" — your token needs %s on %s", perm, repo.Name)
	}
	return ""
}

// listedSet is the merge commits of the merged PRs the dashboard lists,
// per repo: D on such a PR approves the runs on its merge commit.
type listedSet map[string]bool

// covers reports whether a waiting run already shows under a listed PR,
// so the waiting section leaves it out. Only a run the merge itself
// pushed counts: its event is "push" and its head is the merge commit of
// a merged PR listed in the same repo. A workflow_dispatch from the
// production branch, a repository_dispatch or a schedule also carries
// the branch tip as its head, which is usually the last merged PR's merge
// commit; that is a coincidence, not a deploy of that PR, so such a run
// is always listed. A run waiting on an open PR's head is listed too: D
// on an open PR refuses (not merged), and this row is then the only
// place the run can be approved.
func (l listedSet) covers(repo model.Repo, r model.WorkflowRun) bool {
	return r.Event == "push" && l[listedKey(repo, r.HeadSHA)]
}

func listedKey(repo model.Repo, sha string) string {
	return strings.ToLower(repo.String()) + "@" + sha
}

func listedSHAs(prs []*model.PR) listedSet {
	out := listedSet{}
	addSHAs(out, prs)
	return out
}

func addSHAs(set listedSet, prs []*model.PR) {
	for _, p := range prs {
		if p == nil {
			continue
		}
		if p.State == "MERGED" && p.MergeCommit != nil && p.MergeCommit.Oid != "" {
			set[listedKey(p.Repo, p.MergeCommit.Oid)] = true
		}
	}
}

// Apply stores the state. A refresh that stopped at a rate limit before
// this workflow ran hands it nil: the last state stays.
func (w *Workflow) Apply(app workflow.App, s workflow.State) {
	if st, ok := s.(*State); ok && st != nil {
		app.SetState(Name, st)
		w.announce(app)
	}
}

// announce says a run that newly waits on the viewer, once; the first
// state after a start only primes it (the header already counts them).
func (w *Workflow) announce(app workflow.App) {
	now := map[int64]bool{}
	var fresh []*Item
	for _, it := range w.visible(app) {
		if len(it.Mine()) == 0 {
			continue
		}
		now[it.Run.ID] = true
		if w.primed && !w.mine[it.Run.ID] {
			fresh = append(fresh, it)
		}
	}
	w.mine, w.primed = now, true
	switch len(fresh) {
	case 0:
	case 1:
		it := fresh[0]
		app.Notice(fmt.Sprintf("%s waits on you (%s) — D approves it", it.where(), strings.Join(envNames(it.Mine()), ", ")))
	default:
		app.Notice(fmt.Sprintf("%d runs started waiting on you — D on each approves it", len(fresh)))
	}
}

func envNames(pend []model.PendingDeployment) []string {
	out := make([]string, 0, len(pend))
	for _, p := range pend {
		out = append(out, envName(p))
	}
	return out
}

// ---- the list (UI goroutine) ----

// visible is the applied state's runs minus the push runs on the merge
// commit of a PR the dashboard lists (listedSet.covers): a merged review
// PR's, or a merged release's (the release workflow's rows). Those already show under their PR, whose D
// approves them through its merge commit; this is what keeps a release's
// deploy from being listed twice. The worker drops the review PRs' runs
// already; the releases are only known here, after every workflow ran.
func (w *Workflow) visible(app workflow.App) []*Item {
	st, _ := app.State(Name).(*State)
	if st == nil || len(st.Items) == 0 {
		return nil
	}
	listed := listedSHAs(app.AllPRs())
	if p, ok := app.State(releaseName).(workflow.CIProvider); ok && p != nil {
		addSHAs(listed, p.CIPRs())
	}
	shown := map[string]bool{}
	if p, ok := app.State(promoteName).(workflow.ShownRuns); ok && p != nil {
		for _, rr := range p.ShownRuns() {
			shown[fmt.Sprintf("%s#%d", strings.ToLower(rr.Repo.String()), rr.RunID)] = true
		}
	}
	var out []*Item
	for _, it := range st.Items {
		if shown[fmt.Sprintf("%s#%d", strings.ToLower(it.Repo.String()), it.Run.ID)] {
			continue // the change's row shows it, and D there approves it
		}
		if !listed.covers(it.Repo, it.Run) {
			out = append(out, it)
		}
	}
	return out
}

// SearchText is what the filter matches a run row on: the repo, the
// workflow, the title, the branch, who started it and the environments.
func (w *Workflow) SearchText(row workflow.Row) string {
	if row.Kind != RowRun {
		return ""
	}
	it, ok := row.Item.(*Item)
	if !ok {
		return ""
	}
	return strings.Join(searchParts(it), " ")
}

func searchParts(it *Item) []string {
	return append([]string{"waiting run", it.Repo.String(), it.Name(), it.Run.DisplayTitle, it.Trigger(),
		it.Run.Actor.Login, fmt.Sprint(it.Run.ID), it.Num()}, it.Envs()...)
}

func matches(parts, terms []string) bool {
	hay := strings.ToLower(strings.Join(parts, " "))
	for _, t := range terms {
		if !strings.Contains(hay, t) {
			return false
		}
	}
	return true
}

// Sections is the "deploys waiting (N)" section: the runs that match
// the filter, the one waiting longest first.
func (w *Workflow) Sections(app workflow.App, terms []string, _ string) []workflow.Row {
	var rows []workflow.Row
	for _, it := range w.visible(app) {
		if matches(searchParts(it), terms) {
			rows = append(rows, workflow.Row{Kind: RowRun, Item: it})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	head := workflow.Row{Kind: "header", Item: fmt.Sprintf("deploys waiting (%d)", len(rows)), Meta: map[string]any{"icon": "shield"}}
	return append([]workflow.Row{head}, rows...)
}

// RowKinds renders the run rows.
func (w *Workflow) RowKinds() map[string]workflow.RowKind {
	return map[string]workflow.RowKind{
		RowRun: {
			Icon:   "shield",
			Browse: "run", // Enter opens it on GitHub, as o does
			Layout: w.layout,
			Author: func(r workflow.Row) string {
				if it, ok := r.Item.(*Item); ok {
					return text.OrQ(it.Run.Actor.Login)
				}
				return ""
			},
			Segs: w.segs,
			URL: func(app workflow.App, row workflow.Row) string {
				it, ok := row.Item.(*Item)
				if !ok {
					return ""
				}
				return runURL(app, it)
			},
			NumText: func(row workflow.Row) string {
				if it, ok := row.Item.(*Item); ok {
					return it.NumCol()
				}
				return "run"
			},
			Turn: func(_ workflow.App, row workflow.Row) workflow.Turn {
				if it, ok := row.Item.(*Item); ok {
					return it.Turn()
				}
				return workflow.Turn{}
			},
			Title: func(row workflow.Row) string {
				if it, ok := row.Item.(*Item); ok {
					return it.Title()
				}
				return ""
			},
		},
	}
}

// runURL is the run's page: GitHub's html_url, else built from its id.
func runURL(app workflow.App, it *Item) string {
	if it.Run.HTMLURL != "" {
		return it.Run.HTMLURL
	}
	host := ""
	if cfg := app.Config(); cfg != nil {
		host = cfg.GitHub.Host
	}
	return ghapi.RunURL(host, it.Repo, it.Run.ID)
}

// multi reports whether the rows name their repo.
func (w *Workflow) multi(app workflow.App) bool {
	// discovered repos can be any of an organization's: always named
	return w.cfg.Auto || app.MultiRepo() || len(w.cfg.Repos) > 1
}

func maxw(items []workflow.Row, f func(*Item) string, limit int) int {
	n := 0
	for _, r := range items {
		if it, ok := r.Item.(*Item); ok {
			n = max(n, text.Width(f(it)))
		}
	}
	return min(limit, n)
}

func branchText(it *Item) string {
	t := it.Trigger()
	if t == "" {
		return ""
	}
	return glyphs.Ico("branch") + t
}

// chipSegs is a run's environment chips: "approve: <env>" (gold) for one
// the viewer can approve, "waits: <env>" for one that waits on someone
// else, "waiting" when the environments couldn't be read. pos < 0 draws
// no glint (for measuring).
func chipSegs(it *Item, pos int) []text.Seg {
	if len(it.Pending) == 0 {
		return scenes.Chip("waiting", "chip.state")
	}
	mono := theme.Current() == theme.Mono
	var segs []text.Seg
	for i, p := range it.Pending {
		if i > 0 {
			segs = append(segs, text.S(" ", "text"))
		}
		_, left := it.Left[p.Environment.ID]
		switch {
		case left:
			segs = append(segs, scenes.Chip("waits: "+envName(p)+" · automatic", "chip.state")...)
		case p.CurrentUserCanApprove:
			segs = append(segs, scenes.GlintChip("approve: "+envName(p), "chip.await", pos, fx.Ambient, mono)...)
		default:
			segs = append(segs, scenes.Chip("waits: "+envName(p), "chip.state")...)
		}
	}
	return segs
}

func (w *Workflow) layout(app workflow.App, items []workflow.Row, width, numW, repoW int) workflow.Layout {
	chipsW := 0
	for _, r := range items {
		if it, ok := r.Item.(*Item); ok {
			chipsW = max(chipsW, text.SegsWidth(chipSegs(it, -1)))
		}
	}
	cols := workflow.Layout{
		"chips":    min(48, chipsW),
		"workflow": maxw(items, (*Item).Name, 24),
		"branch":   maxw(items, branchText, 32),
		"actor":    workflow.AuthorW(app, maxw(items, func(it *Item) string { return text.OrQ(it.Run.Actor.Login) }, 14)),
		"age":      3,
	}
	if w.multi(app) {
		cols["repo"] = min(workflow.RepoCap(width), max(repoW, maxw(items, func(it *Item) string { return it.Repo.Name }, workflow.RepoCap(width))))
	}
	// narrow: the chips, what D acts on, never go
	return fit(cols, width, numW, "age", "branch", "actor", "workflow", "repo")
}

// fit drops columns in order until the title keeps 24 cells.
func fit(cols workflow.Layout, w, numW int, dropOrder ...string) workflow.Layout {
	fixed := func() int { // gutter 2 + icon 2 + the number column + each column and its gap
		n := 4 + numW + 1
		for _, v := range cols {
			n += v + 1
		}
		return n
	}
	for _, name := range dropOrder {
		if w-fixed() >= 24 {
			break
		}
		delete(cols, name)
	}
	cols["num"] = numW
	return cols
}

func authorStyle(app workflow.App, login string) string {
	l := strings.ToLower(login)
	if l == strings.ToLower(app.Me()) {
		return "author.me"
	}
	if cfg := app.Config(); cfg != nil && cfg.Bots.IsBot(l) {
		return "author.bot"
	}
	return "author"
}

func (w *Workflow) segs(app workflow.App, row workflow.Row, L workflow.Layout, width, pos int) []text.Seg {
	it, ok := row.Item.(*Item)
	if !ok {
		return nil
	}
	// the icon cell stays when the glyph set has no shield (ascii), so
	// the row lines up with the PR rows' columns
	segs := []text.Seg{text.S(text.Pad(glyphs.G("shield"), 1)+" ", "icon.queued")}
	segs = append(segs, text.S(workflow.NumCell(L, it.Repo, it.NumCol())+" ", "num.issue"))
	if rw, ok := L["repo"]; ok {
		segs = append(segs, text.S(text.Pad(text.Ellip(it.Repo.Name, rw), rw)+" ", "stack"))
	}
	if cw, ok := L["chips"]; ok {
		segs = append(segs, text.MarkFirst(text.PadSegs(text.ClipSegs(chipSegs(it, pos), cw), cw), text.ColChip)...)
		segs = append(segs, text.S(" ", "text"))
	}
	if ww, ok := L["workflow"]; ok {
		segs = append(segs, text.S(text.Pad(text.Ellip(it.Name(), ww), ww)+" ", "stack"))
	}
	if bw, ok := L["branch"]; ok {
		segs = append(segs, text.S(text.Pad(text.Ellip(branchText(it), bw), bw)+" ", "muted"))
	}
	if aw, ok := L["actor"]; ok {
		a := text.OrQ(it.Run.Actor.Login)
		segs = append(segs, text.Mark(text.S(text.Pad(text.Ellip(a, aw), aw)+" ", authorStyle(app, a)), text.ColWho))
	}
	if aw, ok := L["age"]; ok {
		age, st := clock.ShortAge(it.Run.CreatedAt, app.Now())
		segs = append(segs, text.S(text.Pad(age, aw)+" ", st))
	}
	tstyle := "title"
	if len(it.Mine()) > 0 {
		tstyle = "title.attn"
	}
	room := width - 3 - text.SegsWidth(segs)
	return append(segs, text.Mark(text.S(text.Ellip(it.Title(), room), tstyle), text.ColTitle))
}

// SummarySegs is "N runs waiting" in the header, gold with ", M on you
// (D)" when some wait on the viewer; nothing when none wait.
func (w *Workflow) SummarySegs(app workflow.App) []text.Seg {
	items := w.visible(app)
	if len(items) == 0 {
		return nil
	}
	mine := 0
	for _, it := range items {
		if len(it.Mine()) > 0 {
			mine++
		}
	}
	txt := fmt.Sprintf("%s%s waiting", glyphs.Ico("shield"), plural(len(items), "run"))
	if mine == 0 {
		return []text.Seg{text.S(txt, "sum.muted")}
	}
	return []text.Seg{text.S(fmt.Sprintf("%s, %d on you (D)", txt, mine), "sum.attn")}
}

// HelpRows are the workflow's help lines.
func (w *Workflow) HelpRows() [][2]string {
	return [][2]string{
		{"runs", "D  on a waiting run: approve the environments you review   X  reject or cancel it   x  read its log   o  open the run on GitHub"},
	}
}

// LegendRows adds the run chips to the help legend.
func (w *Workflow) LegendRows() [][]text.Seg {
	row := []text.Seg{text.S(text.Pad("runs", 10), "section")}
	row = append(row, scenes.Chip("approve: prod", "chip.await")...)
	row = append(row, text.S(" a run waits on you (D)  ", "muted"))
	row = append(row, scenes.Chip("waits: prod", "chip.state")...)
	row = append(row, text.S(" on another reviewer", "muted"))
	return [][]text.Seg{row}
}

// ---- D (action goroutine) ----

// DeployRow is D on a run row: it reads the run's environments again
// (someone may have approved one since the refresh), refuses with who
// can when none is the viewer's, and otherwise approves each of the
// viewer's after a confirm, with approval_comment.
func (w *Workflow) DeployRow(app workflow.App, row workflow.Row) bool {
	if row.Kind != RowRun {
		return false
	}
	it, ok := row.Item.(*Item)
	if !ok {
		return false
	}
	where := it.where()
	if workflow.WriteRefused(app, it.Repo, "approving "+where) {
		return true
	}
	app.Flash(fmt.Sprintf("reading %s's environments...", where))
	pend, err := app.GH().PendingDeployments(app.Context(), it.Repo, it.Run.ID)
	if err != nil {
		app.Fail(fmt.Sprintf("couldn't read %s's environments: %s%s", where, err, tokenHint(err, "Actions: Read", it.Repo)))
		return true
	}
	sort.SliceStable(pend, func(i, j int) bool { return envName(pend[i]) < envName(pend[j]) })
	cur := &Item{Repo: it.Repo, Run: it.Run, Pending: pend, Left: w.leftToAutomation(it.Run, pend)}
	if len(pend) == 0 {
		app.Notice(where + " waits on no environment now — it was approved or rejected since the last refresh")
		app.Refresh(true)
		return true
	}
	me := app.Me()
	mine := cur.Mine()
	if len(mine) == 0 && len(cur.Left) > 0 {
		var by string
		for _, b := range cur.Left {
			by = b
			break
		}
		grace := w.grace
		if grace <= 0 {
			grace = deploys.AutoGrace
		}
		app.Notice(fmt.Sprintf("%s waits on automation (%s), which approves it; it is yours to press once it has waited %s", where, by, deploys.FmtSecs(grace)))
		return true
	}
	if len(mine) == 0 {
		if selfReview(it.Run, pend, me) {
			// GitHub's prevent_self_review: the dispatcher is a reviewer but
			// may not approve their own run; someone else has to, or the run
			// is re-dispatched by another account.
			app.Notice(fmt.Sprintf("%s waits on %s, but %s dispatched it and the environment forbids self-review%s", where, strings.Join(cur.Envs(), ", "), me, reviewersNote(pend)))
			return true
		}
		app.Notice(fmt.Sprintf("%s waits on %s, but %s is not a reviewer%s", where, strings.Join(cur.Envs(), ", "), me, reviewersNote(pend)))
		return true
	}
	lines := make([]string, 0, len(pend))
	var theirs []string
	for _, p := range pend {
		if _, left := cur.Left[p.Environment.ID]; p.CurrentUserCanApprove && !left {
			lines = append(lines, envName(p))
		} else {
			theirs = append(theirs, envName(p))
		}
	}
	if len(theirs) > 0 {
		lines = append(lines, "not yours: "+strings.Join(theirs, ", "))
	}
	q := fmt.Sprintf("approve %s of %s as %s?", plural(len(mine), "deployment"), where, me)
	if s := it.ships(); s != "" {
		q += "\nships " + s
	}
	if !app.Confirm(q + "\n" + strings.Join(lines, "\n")) {
		app.Notice("deployment approval canceled")
		return true
	}
	app.Flash(fmt.Sprintf("approving %s of %s...", plural(len(mine), "deployment"), where))
	comment := w.cfg.Comment(it.Repo, it.Name(), it.Run.ID)
	var done, failed []string
	for _, p := range mine {
		if err := app.GH().ApproveDeployments(app.Context(), it.Repo, it.Run.ID, []int64{p.Environment.ID}, comment); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %s%s", envName(p), err, tokenHint(err, "Deployments: Read and write", it.Repo)))
			continue
		}
		done = append(done, envName(p))
	}
	if len(failed) > 0 {
		app.Fail(fmt.Sprintf("approved %d of %d; failed: %s", len(done), len(mine), strings.Join(failed, "; ")))
	} else {
		app.OK(fmt.Sprintf("approved %s of %s (%s)", plural(len(done), "deployment"), where, strings.Join(done, ", ")))
		app.Celebrate(false)
	}
	app.Refresh(true)
	return true
}

// selfReview reports a run me dispatched that waits on an environment
// naming me as a reviewer (so the refusal is GitHub's self-review rule,
// not a missing reviewer).
func selfReview(run model.WorkflowRun, pend []model.PendingDeployment, me string) bool {
	if me == "" || !strings.EqualFold(run.Actor.Login, me) {
		return false
	}
	for _, p := range pend {
		for _, r := range p.Reviewers {
			if strings.EqualFold(r.Reviewer.Login, me) {
				return true
			}
		}
	}
	return false
}

// reviewersNote is " (prod: bob, team deployers)": who can approve each
// environment, when GitHub said; "" when it named nobody.
func reviewersNote(pend []model.PendingDeployment) string {
	var parts []string
	for _, p := range pend {
		var names []string
		for _, r := range p.Reviewers {
			if n := r.Name(); n != "" && n != "team " {
				names = append(names, n)
			}
		}
		if len(names) > 0 {
			parts = append(parts, envName(p)+": "+strings.Join(names, ", "))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, "; ") + ")"
}

// plural is "1 run" / "3 runs".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// RunTargets offers the selected waiting run to x (re-run, cancel,
// reject, logs).
func (w *Workflow) RunTargets(app workflow.App) []workflow.RunTarget {
	if app.CurrentView() != "list" {
		return nil
	}
	row, ok := app.Selected()
	if !ok || row.Kind != RowRun {
		return nil
	}
	it, ok := row.Item.(*Item)
	if !ok {
		return nil
	}
	why := "waits"
	if envs := it.Envs(); len(envs) > 0 {
		why = "waits on " + strings.Join(envs, ", ")
	}
	return []workflow.RunTarget{{Repo: it.Repo, Run: it.Run, Why: why}}
}

// Turn is the run's: the viewer's when an environment waits on them and
// not on automation; else automation's, or its reviewers'.
func (it *Item) Turn() workflow.Turn {
	since := it.Run.UpdatedAt
	if since.IsZero() || it.Run.CreatedAt.After(since) {
		since = it.Run.CreatedAt
	}
	if mine := it.Mine(); len(mine) > 0 {
		t := workflow.You(keymap.S(keymap.Deploys), "approve "+strings.Join(envNames(mine), ", "), "deploy", workflow.PrioDeploy)
		t.What, t.Since = it.Name(), since
		return t
	}
	if len(it.Pending) == 0 {
		return workflow.Turn{Kind: workflow.TurnOthers, What: "an environment's reviewers", Since: since}
	}
	for _, by := range it.Left {
		t := workflow.Others("automation (" + text.OrQ(by) + ")")
		t.Since = since
		return t
	}
	t := workflow.Others(whoReviews(it.Pending))
	t.Since = since
	return t
}

// whoReviews names who can approve the environments: their required
// reviewers ("team approvers, carol"), else "their reviewers".
func whoReviews(pend []model.PendingDeployment) string {
	seen := map[string]bool{}
	var names []string
	for _, p := range pend {
		for _, r := range p.Reviewers {
			if n := r.Name(); n != "" && n != "team " && !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	if len(names) == 0 {
		return "their reviewers"
	}
	return strings.Join(names, ", ")
}

// RunWait is the environments of a waiting run that are the viewer's to
// approve now (workflow.RunWaits), from the last read.
func (s *State) RunWait(repo model.Repo, runID int64) ([]string, bool) {
	if s == nil {
		return nil, false
	}
	for _, it := range s.Items {
		if it.Run.ID == runID && strings.EqualFold(it.Repo.String(), repo.String()) {
			if len(it.Pending) == 0 {
				return nil, false // the environments were not read
			}
			return envNames(it.Mine()), true
		}
	}
	return nil, false
}
