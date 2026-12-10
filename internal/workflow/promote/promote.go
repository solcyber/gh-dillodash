// Package promote follows a change through a branch-per-tier repo: a PR
// merged into the first tier (dev), the PR that carries it into staging
// (stage) and the go/hold tag it gets there, to production (main), which
// it reaches through the release PR (the release_pr workflow). One row
// per change shows where it is and what its tier's deploy did; P moves it
// one tier on (opens the promotion PR, merges it, tags the unit) and D
// approves the deployment its tier waits on.
package promote

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/keymap"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/scenes"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// Name is the workflow's config table and state key.
const Name = "promote"

// RowChange is a change row's kind.
const RowChange = "promote.change"

// releaseName is the release workflow's state key: its open release PRs
// are the last hop.
const releaseName = "release_pr"

// RepoState is one repo's changes and how many reached production in
// the lookback.
type RepoState struct {
	Repo     model.Repo
	Changes  []*Change
	Released int
	// Carried counts first-tier changes staging already holds by their
	// files though no staging PR names them (not listed).
	Carried int
}

// State is one refresh's repos and warnings.
type State struct {
	Repos    []RepoState
	Warnings []string
}

// ShownRuns are the waiting runs the change rows show
// (workflow.ShownRuns): the runs each row's last read saw waiting.
func (s *State) ShownRuns() []workflow.RepoRun {
	var out []workflow.RepoRun
	for _, c := range s.Changes() {
		for _, r := range c.Runs {
			if r.Status == "waiting" {
				out = append(out, workflow.RepoRun{Repo: c.Repo, RunID: r.ID})
			}
		}
	}
	return out
}

// Changes is every listed change, repo by repo.
func (s *State) Changes() []*Change {
	if s == nil {
		return nil
	}
	var out []*Change
	for _, r := range s.Repos {
		out = append(out, r.Changes...)
	}
	return out
}

type runsCached struct {
	runs    []model.WorkflowRun
	starved starvedJob // a job no runner has picked up, past noRunnerAfter
	settled bool       // every run completed
	failed  bool       // one of them did not pass: read again each refresh
	at      time.Time  // when it was read
}

// runsRecheck is how long a settled, passing commit's runs are trusted
// before they are read again: a re-run of a passing workflow, or one
// started by hand, shows within it. A failed one is read every refresh
// (a conditional request: free when nothing changed), so "re-run failed
// jobs" clears the ✗ on the next refresh, and r reads everything.
const runsRecheck = 15 * time.Minute

// Workflow is the promote workflow.
type Workflow struct {
	workflow.Base
	cfg *config.PromoteConfig

	mu   sync.Mutex
	last map[model.Repo]RepoState // worker: each repo's last good read
	// worker caches: ancestry answers never change; a commit's runs once
	// every run on it completed and passed, for runsRecheck
	ancestry map[string]bool
	runs     map[string]runsCached
	// noRunnerAfter: a tier run quiet this long gets one jobs read, to
	// say when no runner has picked a job up (promote's
	// no_runner_after_secs, release_pr's by default; zero off)
	noRunnerAfter time.Duration
	jobs          deploys.JobsMemo // the quiet runs' last jobs reads
	// commits: a PR's own commits by repo, number and head; a merged PR's
	// never change, and an open one's change only with its head
	commits map[string][]ghapi.CompareCommit
	// merged: each repo's PRs merged into a tier, kept between refreshes
	// so a refresh searches only what merged since the last one
	// (searchSets); fullAt is each repo's last whole read, none after a
	// Flush
	merged map[string]*keptMerged
	fullAt map[model.Repo]time.Time
	// content proof (content.go): a merged PR's changed paths never
	// change; an expression at a full commit oid names one object for
	// good. Both are pruned to what a refresh asked, as ancestry is.
	paths map[string]ghapi.ChangedPaths
	blobs map[string]string
}

var (
	_ workflow.Workflow       = (*Workflow)(nil)
	_ workflow.DeployProvider = (*Workflow)(nil)
	_ workflow.RowDeployer    = (*Workflow)(nil)
)

func init() {
	workflow.Register(Name, func(ctx *workflow.Context) (workflow.Workflow, error) {
		if ctx == nil || ctx.Config == nil || ctx.Config.Promote == nil {
			return nil, nil
		}
		w := New(ctx.Config.Promote)
		w.noRunnerAfter = time.Duration(ctx.Config.Promote.NoRunnerAfterSecs) * time.Second
		return w, nil
	})
}

// New builds the workflow from its config.
func New(cfg *config.PromoteConfig) *Workflow {
	return &Workflow{cfg: cfg, last: map[model.Repo]RepoState{}, ancestry: map[string]bool{}, runs: map[string]runsCached{}, commits: map[string][]ghapi.CompareCommit{},
		merged: map[string]*keptMerged{}, fullAt: map[model.Repo]time.Time{}, noRunnerAfter: deploys.NoRunnerAfter,
		paths: map[string]ghapi.ChangedPaths{}, blobs: map[string]string{}}
}

// Name is "promote".
func (w *Workflow) Name() string { return Name }

// Order puts the section after the releases (the last hop is theirs),
// before the maintenance window.
func (w *Workflow) Order() int { return 26 }

// Config is the workflow's config.
func (w *Workflow) Config() *config.PromoteConfig { return w.cfg }

// ProvidesDeploys: a change's tier can wait on an environment, so the
// list's key bar shows D.
func (w *Workflow) ProvidesDeploys() bool { return true }

// ---- refresh (worker goroutine) ----

// ListFree: Refresh reads its own repos, not the list, so it starts
// beside the list reads.
func (w *Workflow) ListFree() bool { return true }

// Refresh reads the promotion PRs of every repo at once (searchSets),
// and each repo's staging units ahead of production and their tags
// beside them; then it places every change and reads the runs on each
// change's tier commit. A repo that can't be read keeps its last rows
// with a warning; a rate limit stops the refresh with the last state.
func (w *Workflow) Refresh(ctx context.Context, gh ghapi.Client, _ []model.Repo, _ []*model.PR, _ []*model.Issue) (workflow.State, []string, error) {
	st := &State{}
	var warns []string
	now := clock.Now()
	since := now.AddDate(0, 0, -w.cfg.LookbackDays)
	// the searches and every repo's compare and tags side by side (the
	// client caps what is in flight); a rate limit cancels the rest,
	// which would only meet the same wall
	var (
		sets    map[model.Repo]ghapi.PromoteSet
		setErrs map[model.Repo]error
	)
	fetched := make([]repoFetch, len(w.cfg.Repos))
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		defer workflow.Recover(&err)
		sets, setErrs, err = w.searchSets(gctx, gh, now, since)
		return err
	})
	for i, repo := range w.cfg.Repos {
		g.Go(func() error {
			fetched[i] = w.fetchRepo(gctx, gh, repo)
			if ghapi.IsRateLimit(fetched[i].err) {
				return fetched[i].err
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		if !ghapi.IsRateLimit(err) {
			// a search that panicked: every repo keeps its last rows
			for _, repo := range w.cfg.Repos {
				warns = append(warns, fmt.Sprintf("promote: %s: %s", repo.Name, err))
			}
			return w.lastState(warns), warns, nil
		}
		return w.lastState(warns), warns, err
	}
	type read struct {
		rs    RepoState
		notes []string
		err   error
	}
	reads := make([]read, len(w.cfg.Repos))
	g, gctx = errgroup.WithContext(ctx)
	for i, repo := range w.cfg.Repos {
		if err := firstErr(setErrs[repo], fetched[i].err); err != nil {
			reads[i].err = err
			continue
		}
		g.Go(func() error {
			rs, notes, err := w.readRepo(gctx, gh, repo, sets[repo], fetched[i])
			reads[i] = read{rs, notes, err}
			if ghapi.IsRateLimit(err) {
				return err
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return w.lastState(warns), warns, err
	}
	for i, repo := range w.cfg.Repos {
		rs, notes, err := reads[i].rs, reads[i].notes, reads[i].err
		if err != nil {
			warns = append(warns, fmt.Sprintf("promote: %s: %s", repo.Name, err))
			if prev, ok := w.lastRepo(repo); ok {
				st.Repos = append(st.Repos, prev)
			}
			continue
		}
		warns = append(warns, notes...)
		w.mu.Lock()
		w.last[repo] = rs
		w.mu.Unlock()
		st.Repos = append(st.Repos, rs)
	}
	st.Warnings = warns
	return st, warns, nil
}

func (w *Workflow) lastRepo(repo model.Repo) (RepoState, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	rs, ok := w.last[repo]
	return rs, ok
}

func (w *Workflow) lastState(warns []string) *State {
	st := &State{Warnings: warns}
	for _, repo := range w.cfg.Repos {
		if rs, ok := w.lastRepo(repo); ok {
			st.Repos = append(st.Repos, rs)
		}
	}
	return st
}

// repoFetch is what a repo's rows need beside its PRs: the compare of
// production...staging and the go and hold tags.
type repoFetch struct {
	cmp              ghapi.CompareResult
	goTags, holdTags []string
	err              error
}

// fetchRepo reads a repo's compare and tags side by side; the first
// error in that order wins.
func (w *Workflow) fetchRepo(ctx context.Context, gh ghapi.Client, repo model.Repo) repoFetch {
	var (
		f    repoFetch
		errs [3]error
		wg   sync.WaitGroup
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		defer workflow.Recover(&errs[0])
		f.cmp, errs[0] = gh.Compare(ctx, repo, w.cfg.Prod(), w.cfg.Stage())
	}()
	go func() {
		defer wg.Done()
		defer workflow.Recover(&errs[1])
		f.goTags, errs[1] = gh.TagRefs(ctx, repo, w.cfg.GoTagPrefix)
	}()
	go func() {
		defer wg.Done()
		defer workflow.Recover(&errs[2])
		f.holdTags, errs[2] = gh.TagRefs(ctx, repo, w.cfg.HoldTagPrefix)
	}()
	wg.Wait()
	if errs[0] != nil {
		errs[0] = fmt.Errorf("comparing %s...%s: %w", w.cfg.Prod(), w.cfg.Stage(), errs[0])
	}
	f.err = firstErr(errs[:]...)
	return f
}

func (w *Workflow) readRepo(ctx context.Context, gh ghapi.Client, repo model.Repo, set ghapi.PromoteSet, f repoFetch) (RepoState, []string, error) {
	rs := RepoState{Repo: repo}
	cmp, goTags, holdTags := f.cmp, f.goTags, f.holdTags
	units, ahead, ok := StageOrder(cmp)
	in := Inputs{
		Repo: repo, First: w.cfg.First(), Stage: w.cfg.Stage(), Prod: w.cfg.Prod(),
		Set: set, Units: units, Ahead: ahead, AheadOK: ok,
		Go: tagNumbers(goTags, w.cfg.GoTagPrefix), Hold: tagNumbers(holdTags, w.cfg.HoldTagPrefix),
		BackmergeTitle: w.cfg.BackmergeTitle, BranchPrefix: w.cfg.BranchPrefix,
		StageHead: cmp.HeadSHA(), ProdHead: cmp.BaseSHA,
	}
	// the first tier's tip moves, so it is read again each refresh, and
	// only when a content proof asks for it (prefetchAncestry)
	tip := &tipRead{}
	if err := w.prefetchAncestry(ctx, gh, in, tip); err != nil {
		return rs, nil, err
	}
	var limit error
	askedPairs := map[string]bool{}
	in.Contains = func(sha, head string) bool {
		if sha == "" || head == "" || limit != nil {
			return false
		}
		askedPairs[ancestryKey(repo, sha, head)] = true
		if v, hit := w.ancestryOf(repo, sha, head); hit {
			return v
		}
		// the prefetch asks for every pair Locate can reach; this is the
		// backstop, one at a time as before
		v, err := gh.IsAncestor(ctx, repo, sha, head)
		if err != nil {
			if ghapi.IsRateLimit(err) {
				limit = err
			}
			return false
		}
		w.noteAncestry(repo, sha, head, v)
		return v
	}
	// the prefetch read every PR's commits Locate asks for; a read that
	// failed is unknown, and the PR stays listed
	asked := map[string]bool{}
	in.Commits = func(p *model.PR) []ghapi.CompareCommit {
		asked[commitsKey(repo, p)] = true
		v, _ := w.commitsOf(repo, p)
		return v
	}
	in.FirstTip = tip.get
	askedPaths, askedBlobs := map[string]bool{}, map[string]bool{}
	in.Paths = func(p *model.PR) ([]string, bool) {
		askedPaths[pathsKey(repo, p)] = true
		return w.pathsKept(repo, p)
	}
	in.Blob = func(expr string) (string, bool) {
		askedBlobs[blobKey(repo, expr)] = true
		return w.blobOf(repo, expr)
	}
	located := LocateAll(in)
	changes, released := located.Changes, located.Released
	if limit == nil {
		w.pruneCommits(repo, asked)
		w.pruneAncestry(repo, askedPairs)
		w.pruneContent(repo, askedPaths, askedBlobs)
	}
	if limit != nil {
		return rs, nil, limit
	}
	// each change's tier runs side by side
	runs := make([][]model.WorkflowRun, len(changes))
	starved := make([]starvedJob, len(changes))
	runErrs := make([]error, len(changes))
	g, gctx := errgroup.WithContext(ctx)
	for i, c := range changes {
		g.Go(func() error {
			runs[i], starved[i], runErrs[i] = w.tierRuns(gctx, gh, repo, c.SHA(), w.tierName(c))
			if ghapi.IsRateLimit(runErrs[i]) {
				return runErrs[i]
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return rs, nil, err
	}
	keep := map[string]bool{}
	for i, c := range changes {
		keep[runsKey(repo, c.SHA(), w.tierName(c))] = true
		if runErrs[i] != nil {
			set.Notes = append(set.Notes, fmt.Sprintf("promote: %s #%d's runs: %s", repo.Name, c.Number(), runErrs[i]))
			continue
		}
		c.Runs = runs[i]
		if st := starved[i]; st.waited > 0 {
			c.NoRunner = st.waited
			c.NoRunnerText = deploys.NoRunnerText(st.job, false, st.waited)
		}
	}
	w.pruneRuns(repo, keep)
	rs.Changes, rs.Released, rs.Carried = changes, released, located.Carried
	return rs, set.Notes, nil
}

// ancestryRounds bounds the prefetch's dry runs of Locate.
const ancestryRounds = 6 // commits, then the ancestry that proves a back-merge, then the linking it frees; paths, then blobs, then the tip's ancestry for the content proof

// prefetchAncestry asks, side by side, every ancestry question Locate
// will ask that the cache can't answer: a dry run of Locate records the
// misses (answering no, which only widens what it asks), they are
// fetched at once, and the dry run repeats until nothing is missing.
// The answers are fixed points (two commits), so they are kept for good.
// Only a rate limit is an error; any other failure leaves the pair to
// Locate's own backstop.
func (w *Workflow) prefetchAncestry(ctx context.Context, gh ghapi.Client, in Inputs, tip *tipRead) error {
	type pair struct{ sha, head string }
	var failedMu sync.Mutex
	failed := map[int]bool{} // commit reads that failed: unknown this refresh
	pathsFailed := map[int]bool{}
	blobsFailed := map[string]bool{}
	for round := 0; round < ancestryRounds; round++ {
		var misses []pair
		var prMisses []*model.PR
		var pathMisses []*model.PR
		var blobMisses []string
		seen := map[pair]bool{}
		seenPR := map[int]bool{}
		seenPaths := map[int]bool{}
		seenBlob := map[string]bool{}
		in.Paths = func(p *model.PR) ([]string, bool) {
			if v, ok, hit := w.pathsHit(in.Repo, p); hit {
				return v, ok
			}
			if !seenPaths[p.Number] && !pathsFailed[p.Number] {
				seenPaths[p.Number] = true
				pathMisses = append(pathMisses, p)
			}
			return nil, false
		}
		in.Blob = func(expr string) (string, bool) {
			if v, hit := w.blobOf(in.Repo, expr); hit {
				return v, true
			}
			if !seenBlob[expr] && !blobsFailed[expr] {
				seenBlob[expr] = true
				blobMisses = append(blobMisses, expr)
			}
			return "", false
		}
		in.Commits = func(p *model.PR) []ghapi.CompareCommit {
			if v, hit := w.commitsOf(in.Repo, p); hit {
				return v
			}
			if !seenPR[p.Number] && !failed[p.Number] {
				seenPR[p.Number] = true
				prMisses = append(prMisses, p)
			}
			return nil
		}
		in.Contains = func(sha, head string) bool {
			if sha == "" || head == "" {
				return false
			}
			if v, hit := w.ancestryOf(in.Repo, sha, head); hit {
				return v
			}
			if p := (pair{sha, head}); !seen[p] {
				seen[p] = true
				misses = append(misses, p)
			}
			return false
		}
		tipMiss := false
		in.FirstTip = func() (string, bool) {
			if tip.read {
				return tip.get()
			}
			tipMiss = true
			return "", false
		}
		Locate(in)
		if len(misses) == 0 && len(prMisses) == 0 && len(pathMisses) == 0 && len(blobMisses) == 0 && !tipMiss {
			return nil
		}
		g, gctx := errgroup.WithContext(ctx)
		g.SetLimit(16) // the client sends 8 at a time; this bounds the goroutines
		for _, p := range prMisses {
			g.Go(func() error {
				v, err := gh.PRCommits(gctx, in.Repo, p.Number)
				if err != nil {
					if ghapi.IsRateLimit(err) {
						return err
					}
					failedMu.Lock()
					failed[p.Number] = true // unknown: listed, asked again next refresh
					failedMu.Unlock()
					return nil
				}
				w.noteCommits(in.Repo, p, v)
				return nil
			})
		}
		if tipMiss {
			g.Go(func() error {
				h, err := gh.BranchHead(gctx, in.Repo, in.First)
				if err != nil && ghapi.IsRateLimit(err) {
					return err
				}
				tip.read, tip.oid = true, h // a failed read: "" proves nothing
				return nil
			})
		}
		if len(pathMisses) > 0 {
			g.Go(func() error {
				nums := make([]int, len(pathMisses))
				for i, p := range pathMisses {
					nums[i] = p.Number
				}
				got, err := gh.ChangedPaths(gctx, in.Repo, nums)
				if err != nil && ghapi.IsRateLimit(err) {
					return err
				}
				for _, p := range pathMisses {
					v, ok := got[p.Number]
					if !ok {
						failedMu.Lock()
						pathsFailed[p.Number] = true // unknown: listed, asked again next refresh
						failedMu.Unlock()
						continue
					}
					w.notePaths(in.Repo, p, v)
				}
				return nil
			})
		}
		if len(blobMisses) > 0 {
			g.Go(func() error {
				got, err := gh.BlobOids(gctx, in.Repo, blobMisses)
				if err != nil && ghapi.IsRateLimit(err) {
					return err
				}
				for _, e := range blobMisses {
					v, ok := got[e]
					if !ok {
						failedMu.Lock()
						blobsFailed[e] = true
						failedMu.Unlock()
						continue
					}
					w.noteBlob(in.Repo, e, v)
				}
				return nil
			})
		}
		for _, p := range misses {
			g.Go(func() error {
				v, err := gh.IsAncestor(gctx, in.Repo, p.sha, p.head)
				if err != nil {
					if ghapi.IsRateLimit(err) {
						return err
					}
					return nil
				}
				w.noteAncestry(in.Repo, p.sha, p.head, v)
				return nil
			})
		}
		if err := g.Wait(); err != nil {
			return err
		}
	}
	return nil
}

// commitsKey keys a PR's commits by its head, so an open PR pushed to
// is read again.
func commitsKey(repo model.Repo, p *model.PR) string {
	return fmt.Sprintf("%s#%d@%s", repo, p.Number, p.HeadRefOid)
}

// commitsOf is a PR's kept commits; hit false when they were never read
// (or the read failed).
func (w *Workflow) commitsOf(repo model.Repo, p *model.PR) ([]ghapi.CompareCommit, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	v, hit := w.commits[commitsKey(repo, p)]
	return v, hit
}

func (w *Workflow) noteCommits(repo model.Repo, p *model.PR, cs []ghapi.CompareCommit) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.commits[commitsKey(repo, p)] = append([]ghapi.CompareCommit{}, cs...) // never nil: read
}

// pruneCommits keeps only the commits of the PRs a repo's Locate asked
// about this refresh (the rest left the lookback or moved their head).
func (w *Workflow) pruneCommits(repo model.Repo, asked map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	prefix := repo.String() + "#"
	for k := range w.commits {
		if strings.HasPrefix(k, prefix) && !asked[k] {
			delete(w.commits, k)
		}
	}
}

// ancestryKey keys an ancestry answer by repo and both commits.
func ancestryKey(repo model.Repo, sha, head string) string {
	return repo.String() + "|" + sha + "|" + head
}

func (w *Workflow) ancestryOf(repo model.Repo, sha, head string) (bool, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	v, hit := w.ancestry[ancestryKey(repo, sha, head)]
	return v, hit
}

func (w *Workflow) noteAncestry(repo model.Repo, sha, head string, v bool) {
	w.mu.Lock()
	w.ancestry[ancestryKey(repo, sha, head)] = v
	w.mu.Unlock()
}

// pruneAncestry keeps only the answers a repo's Locate asked for this
// refresh: the rest are about PRs that left the lookback (an answer
// never changes, so one asked again is read again only if it went).
func (w *Workflow) pruneAncestry(repo model.Repo, asked map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	prefix := repo.String() + "|"
	for k := range w.ancestry {
		if strings.HasPrefix(k, prefix) && !asked[k] {
			delete(w.ancestry, k)
		}
	}
}

// firstErr is the first non-nil error.
func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// tierRuns is the newest run of each of sha's own workflows (tierRunsOf),
// cached while every run on it completed and passed, for runsRecheck.
func (w *Workflow) tierRuns(ctx context.Context, gh ghapi.Client, repo model.Repo, sha, branch string) ([]model.WorkflowRun, starvedJob, error) {
	if sha == "" {
		return nil, starvedJob{}, nil
	}
	key := runsKey(repo, sha, branch)
	w.mu.Lock()
	c, ok := w.runs[key]
	w.mu.Unlock()
	if ok && c.settled && !c.failed && clock.Now().Sub(c.at) < runsRecheck {
		return c.runs, c.starved, nil
	}
	all, err := gh.WorkflowRuns(ctx, repo, sha)
	if err != nil {
		return nil, starvedJob{}, err
	}
	runs := tierRunsOf(all, branch)
	// a run quiet past noRunnerAfter: one jobs read, to tell a job no
	// runner has picked up (a failed read keeps the plain "deploying")
	var st starvedJob
	now := clock.Now()
	for _, r := range runs {
		if !deploys.Quiet(r, now, w.noRunnerAfter) {
			continue
		}
		jobs, err := w.jobs.Read(ctx, gh, repo, r, now)
		if err != nil {
			continue
		}
		if j, waited, ok := deploys.Starved(jobs, now, w.noRunnerAfter); ok && waited > st.waited {
			st = starvedJob{job: j, waited: waited}
		}
	}
	settled, failed := len(runs) > 0, false
	for _, r := range runs {
		if r.Status != "completed" {
			settled = false
		} else if !passed(r) {
			failed = true
		}
	}
	w.mu.Lock()
	w.runs[key] = runsCached{runs: runs, starved: st, settled: settled, failed: failed, at: clock.Now()}
	w.mu.Unlock()
	return runs, st, nil
}

type starvedJob struct {
	job    model.WorkflowJob
	waited time.Duration
}

// runsKey keys a commit's runs by tier too: they are filtered by the
// tier's branch, so one commit on two tiers is two entries.
func runsKey(repo model.Repo, sha, branch string) string {
	return repo.String() + "@" + sha + "|" + branch
}

// pruneRuns keeps only the runs of the commits a repo's refresh read
// (the rest left the list), so the cache doesn't grow for the session.
func (w *Workflow) pruneRuns(repo model.Repo, keep map[string]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	prefix := repo.String() + "@"
	for k := range w.runs {
		if strings.HasPrefix(k, prefix) && !keep[k] {
			delete(w.runs, k)
		}
	}
}

// Flush forgets every cached run (workflow.Flusher) and asks for a
// whole read of the merged PRs: r reads them again.
func (w *Workflow) Flush() {
	w.mu.Lock()
	w.runs = map[string]runsCached{}
	w.fullAt = map[model.Repo]time.Time{}
	w.mu.Unlock()
}

// passed is a completed run that didn't fail.
func passed(r model.WorkflowRun) bool {
	switch r.Conclusion {
	case "success", "skipped", "neutral":
		return true
	}
	return false
}

// tierRunsOf is what a tier's chip counts on sha: the branch's own runs,
// the newest of each workflow (model.LatestPerWorkflow, where a canceled
// or skipped run gives way to an older run of the same workflow that did
// something).
//
// A pull request's runs are left out: a release PR from the tier branch
// has the same head commit, so its CI (canceled when the release is
// re-cut, say) would otherwise stand in for the branch's push CI. Its
// head_branch is the tier's too, so the event is what tells them apart.
// A push run must be on branch itself (when the run names one): the same
// commit pushed to another branch or a tag runs that ref's CI, not the
// tier's. GitHub's own dynamic runs are left out too, except Pages,
// which is a deploy.
func tierRunsOf(all []model.WorkflowRun, branch string) []model.WorkflowRun {
	out := model.LatestPerWorkflow(all, func(r model.WorkflowRun) bool {
		if strings.HasPrefix(r.Event, "pull_request") || (r.Event == "dynamic" && !strings.HasPrefix(r.Path, "dynamic/pages/")) {
			return false
		}
		return r.Event != "push" || branch == "" || r.HeadBranch == "" || r.HeadBranch == branch
	}, 0)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func canceled(r model.WorkflowRun) bool {
	return r.Status == "completed" && r.Conclusion == "cancelled" // GitHub's conclusion
}

// Apply stores the state.
func (w *Workflow) Apply(app workflow.App, s workflow.State) {
	if st, ok := s.(*State); ok && st != nil {
		app.SetState(Name, st)
	}
}

func state(app workflow.App) *State {
	st, _ := app.State(Name).(*State)
	return st
}

// ---- deploy state ----

// Deploy is a change's tier deploy, summed over its runs.
type Deploy int

const (
	DeployNone Deploy = iota
	DeployOK
	DeployRunning
	DeployWaiting
	DeployFailed
	DeployCanceled
)

// deployOf sums the runs: waiting beats failed beats running beats
// canceled beats ok. A canceled deploy is not a failure, but nothing
// (or only part) deployed and nothing is coming: it is surfaced too.
func deployOf(runs []model.WorkflowRun) (Deploy, string) {
	d, name := DeployNone, ""
	rank := func(x Deploy) int {
		return map[Deploy]int{DeployNone: 0, DeployOK: 1, DeployCanceled: 2, DeployRunning: 3, DeployFailed: 4, DeployWaiting: 5}[x]
	}
	for _, r := range runs {
		var x Deploy
		switch {
		case r.Status == "waiting":
			x = DeployWaiting
		case r.Status != "completed":
			x = DeployRunning
		case passed(r):
			x = DeployOK
		case canceled(r):
			x = DeployCanceled
		default:
			x = DeployFailed
		}
		if rank(x) > rank(d) {
			d, name = x, r.Name
		}
	}
	return d, name
}

// ---- the list (UI goroutine) ----

func (w *Workflow) tierName(c *Change) string {
	switch c.Where {
	case OnFirst:
		return w.cfg.First()
	case Promoting, OnStage:
		return w.cfg.Stage()
	}
	return w.cfg.Prod()
}

// whereChip is the change's place: "on dev", "→ stage #224 · p merges",
// "stage · untagged", "stage · go", "stage · go · after #612".
func (w *Workflow) whereChip(c *Change) (string, string) {
	switch c.Where {
	case OnFirst:
		return "on " + w.cfg.First(), "chip.state"
	case Promoting:
		lbl := fmt.Sprintf("%s %s #%d", glyphs.G("arrow"), w.cfg.Stage(), c.Promo.Number)
		switch strings.ToUpper(c.Promo.MergeStateStatus) {
		case "CLEAN", "HAS_HOOKS":
			return lbl + " · ready", "chip.await"
		case "DIRTY":
			return lbl + " · conflicts", "chip.fail"
		case "BEHIND":
			return lbl + " · behind", "chip.state"
		case "DRAFT":
			return lbl + " · draft", "chip.draft"
		default:
			return lbl + " · checks", "chip.state"
		}
	case OnStage:
		switch c.Tag {
		case "go":
			if c.BlockedBy > 0 {
				return fmt.Sprintf("%s · go · after %s", w.cfg.Stage(), c.blocker()), "chip.state"
			}
			return w.cfg.Stage() + " · go", "chip.approved"
		case "hold":
			return w.cfg.Stage() + " · hold", "chip.state"
		default:
			if w.cfg.TagByHand {
				return w.cfg.Stage() + " · untagged", "chip.await"
			}
			// the automation tags it: nothing for anyone to do yet,
			// unless its deploy failed
			switch d, _ := deployOf(c.Runs); d {
			case DeployFailed:
				return w.cfg.Stage() + " · deploy failed", "chip.fail"
			case DeployCanceled:
				return w.cfg.Stage() + " · deploy canceled", "chip.fail"
			case DeployOK:
				return w.cfg.Stage() + " · awaiting tag", "chip.state"
			}
			return w.cfg.Stage() + " · awaiting deploy", "chip.state"
		}
	}
	return "on " + w.cfg.Prod(), "chip.released"
}

// deployChip is the tier deploy: "dev ✓", "stage deploying", "stage
// waits · D" (gold: the wait is the viewer's, or nobody read whose it
// is), "stage waits" (somebody else's), "stage ✗ <workflow>", "stage
// canceled <workflow>", or nothing without runs.
func (w *Workflow) deployChip(app workflow.App, c *Change) (string, string) {
	d, name := deployOf(c.Runs)
	tier := w.tierName(c)
	switch d {
	case DeployOK:
		return glyphs.Ico("pass") + tier, "chip.merged"
	case DeployRunning:
		if c.NoRunner > 0 {
			return glyphs.Ico("wait") + tier + " no runner · " + deploys.FmtSecs(c.NoRunner), "chip.queued"
		}
		return glyphs.Ico("wait") + tier + " deploying", "chip.queued"
	case DeployWaiting:
		mine, known := waitOf(app, c)
		switch {
		case !known:
			return glyphs.Ico("wait") + tier + " waits · D", "chip.state" // whose is unread: D reads it
		case len(mine) == 0:
			return glyphs.Ico("wait") + tier + " waits", "chip.state"
		}
		return glyphs.Ico("wait") + tier + " waits · D", "chip.await"
	case DeployFailed:
		return glyphs.Ico("fail") + tier + " " + text.Ellip(name, 18), "chip.fail"
	case DeployCanceled:
		return glyphs.Ico("skip") + tier + " canceled " + text.Ellip(name, 14), "chip.fail"
	}
	return "", ""
}

func searchParts(w *Workflow, c *Change) []string {
	where, _ := w.whereChip(c)
	return []string{"promote", c.Repo.String(), fmt.Sprintf("#%d", c.Number()), c.Title(), c.Author(), where, w.tierName(c), c.Tag}
}

// SearchText is what the filter matches a change row on.
func (w *Workflow) SearchText(row workflow.Row) string {
	c, ok := row.Item.(*Change)
	if !ok || row.Kind != RowChange {
		return ""
	}
	return strings.Join(searchParts(w, c), " ")
}

// Sections is the "promote (N)" section: the changes on their way, repo
// by repo, furthest along first.
func (w *Workflow) Sections(app workflow.App, terms []string, _ string) []workflow.Row {
	parts := func(c *Change) []string { return searchParts(w, c) }
	return workflow.Section("promote", "branch", RowChange, state(app).Changes(), parts, terms)
}

// SummarySegs is "N to promote" in the header, gold with ", M wait (D)"
// when a tier deploy waits on an environment.
func (w *Workflow) SummarySegs(app workflow.App) []text.Seg {
	cs := state(app).Changes()
	if len(cs) == 0 {
		return nil
	}
	waiting := 0
	for _, c := range cs {
		if d, _ := deployOf(c.Runs); d == DeployWaiting {
			waiting++
		}
	}
	txt := fmt.Sprintf("%s%d to promote", glyphs.Ico("branch"), len(cs))
	if waiting == 0 {
		return []text.Seg{text.S(txt, "sum.muted")}
	}
	return []text.Seg{text.S(fmt.Sprintf("%s, %d deploy waits (D)", txt, waiting), "sum.attn")}
}

// RowKinds renders the change rows.
func (w *Workflow) RowKinds() map[string]workflow.RowKind {
	return map[string]workflow.RowKind{
		RowChange: {
			Icon:   "branch",
			Layout: w.layout,
			Author: func(r workflow.Row) string {
				if c, ok := r.Item.(*Change); ok {
					return c.Author()
				}
				return ""
			},
			Segs: w.segs,
			URL: func(app workflow.App, row workflow.Row) string {
				c, ok := row.Item.(*Change)
				if !ok {
					return ""
				}
				host := ""
				if cfg := app.Config(); cfg != nil {
					host = cfg.GitHub.Host
				}
				if c.Where != OnFirst && c.Promo != nil {
					return ghapi.PRURL(host, c.Repo, c.Promo.Number)
				}
				return ghapi.PRURL(host, c.Repo, c.Number())
			},
			Open: func(app workflow.App, row workflow.Row) bool {
				c, ok := row.Item.(*Change)
				if !ok {
					return false
				}
				n := c.Number()
				if c.Where == Promoting && c.Promo != nil {
					n = c.Promo.Number // the PR to review and merge
				}
				app.OpenDetail(c.Repo, n, "pr", nil)
				return true
			},
			Title: func(row workflow.Row) string {
				if c, ok := row.Item.(*Change); ok {
					return c.Title()
				}
				return ""
			},
			Turn: func(app workflow.App, row workflow.Row) workflow.Turn {
				c, _ := row.Item.(*Change)
				return w.turn(app, c)
			},
			NumText: func(row workflow.Row) string {
				if c, ok := row.Item.(*Change); ok {
					return fmt.Sprintf("#%d", c.Number())
				}
				return ""
			},
		},
	}
}

func (w *Workflow) layout(app workflow.App, items []workflow.Row, width, numW, repoW int) workflow.Layout {
	whereW, deployW, authorW := 0, 0, 0
	for _, r := range items {
		c, ok := r.Item.(*Change)
		if !ok {
			continue
		}
		wl, _ := w.whereChip(c)
		dl, _ := w.deployChip(app, c)
		whereW = max(whereW, text.SegsWidth(scenes.Chip(wl, "chip.state")))
		if dl != "" {
			deployW = max(deployW, text.SegsWidth(scenes.Chip(dl, "chip.state")))
		}
		authorW = max(authorW, text.Width(c.Author()))
	}
	cols := workflow.Layout{"where": min(34, whereW), "author": workflow.AuthorW(app, min(14, authorW)), "age": 3}
	if deployW > 0 {
		cols["deploy"] = min(30, deployW)
	}
	if len(w.cfg.Repos) > 1 || app.MultiRepo() {
		maxRepo := 0
		for _, r := range items {
			if c, ok := r.Item.(*Change); ok {
				maxRepo = max(maxRepo, text.Width(c.Repo.Name))
			}
		}
		cols["repo"] = min(workflow.RepoCap(width), max(repoW, maxRepo))
	}
	return workflow.FitColumns(cols, width, numW, workflow.MinTitle, "age", "author", "deploy", "repo")
}

func (w *Workflow) segs(app workflow.App, row workflow.Row, L workflow.Layout, width, pos int) []text.Seg {
	c, ok := row.Item.(*Change)
	if !ok {
		return nil
	}
	segs := []text.Seg{text.S(text.Pad(glyphs.G("branch"), 1)+" ", "icon.queued")}
	segs = append(segs, text.S(workflow.NumCell(L, c.Repo, fmt.Sprintf("#%d", c.Number()))+" ", "num"))
	if rw, ok := L["repo"]; ok {
		segs = append(segs, text.S(text.Pad(text.Ellip(c.Repo.Name, rw), rw)+" ", "stack"))
	}
	if ww, ok := L["where"]; ok {
		lbl, st := w.whereChip(c)
		segs = append(segs, text.MarkFirst(text.PadSegs(text.ClipSegs(scenes.Chip(lbl, st), ww), ww), text.ColChip)...)
		segs = append(segs, text.S(" ", "text"))
	}
	if dw, ok := L["deploy"]; ok {
		lbl, st := w.deployChip(app, c)
		var chip []text.Seg
		if lbl != "" {
			chip = scenes.Chip(lbl, st)
		}
		segs = append(segs, text.PadSegs(text.ClipSegs(chip, dw), dw)...)
		segs = append(segs, text.S(" ", "text"))
	}
	if aw, ok := L["author"]; ok {
		a := text.OrQ(c.Author())
		st := "author"
		if strings.EqualFold(a, app.Me()) {
			st = "author.me"
		} else if cfg := app.Config(); cfg != nil && cfg.Bots.IsBot(a) {
			st = "author.bot"
		}
		segs = append(segs, text.Mark(text.S(text.Pad(text.Ellip(a, aw), aw)+" ", st), text.ColWho))
	}
	if aw, ok := L["age"]; ok {
		age, st := clock.ShortAge(c.Since(), app.Now())
		segs = append(segs, text.S(text.Pad(age, aw)+" ", st))
	}
	tstyle := "title"
	if t := w.turn(app, c); t.Kind == workflow.TurnYou {
		tstyle = "title.attn"
	}
	room := width - 3 - text.SegsWidth(segs)
	return append(segs, text.TitleSeg(c.Title(), room, tstyle))
}

// HelpRows are the workflow's help lines.
func (w *Workflow) HelpRows() [][2]string {
	return [][2]string{
		{"promote", fmt.Sprintf("P  on a change: move it one tier on (%s: open the promotion PR · → %s: merge it · %s: %s)   D  approve the deploy its tier waits on   ↵  open its PR",
			w.cfg.First(), w.cfg.Stage(), w.cfg.Stage(), w.tagVerb())},
	}
}

// tagVerb is what P does on a staging unit.
func (w *Workflow) tagVerb() string {
	if w.cfg.TagByHand {
		return "tag go or hold"
	}
	return "flip go and hold; tagging is automatic"
}

// LegendRows adds the promote chips to the help legend.
func (w *Workflow) LegendRows() [][]text.Seg {
	row := []text.Seg{text.S(text.Pad("promote", 10), "section")}
	row = append(row, scenes.Chip("on "+w.cfg.First(), "chip.state")...)
	row = append(row, text.S(" P opens the promotion  ", "muted"))
	if w.cfg.TagByHand {
		row = append(row, scenes.Chip(w.cfg.Stage()+" · untagged", "chip.await")...)
		row = append(row, text.S(" P tags it  ", "muted"))
	} else {
		row = append(row, scenes.Chip(w.cfg.Stage()+" · awaiting deploy", "chip.state")...)
		row = append(row, text.S(" tagged go when its deploy succeeds  ", "muted"))
	}
	row = append(row, scenes.Chip(w.cfg.Stage()+" · go", "chip.approved")...)
	row = append(row, text.S(" rides the next release", "muted"))
	return [][]text.Seg{row}
}

// Keys is P.
func (w *Workflow) Keys() []workflow.Key {
	return []workflow.Key{{View: "list", Ch: keymap.S(keymap.Promote), Label: "promote", Priority: 25, Handler: w.doPromote, Offer: w.offerPromote}}
}

// offerPromote: P acts on a change row, and says which step it takes.
func (w *Workflow) offerPromote(f workflow.Focus) (string, bool) {
	if !f.HasRow || f.Row.Kind != RowChange {
		return "", false
	}
	c, ok := f.Row.Item.(*Change)
	if !ok || c == nil {
		return "", false
	}
	switch c.Where {
	case OnFirst:
		return "open the promotion PR", true
	case Promoting:
		return "merge the promotion", true
	case OnStage:
		switch {
		case w.cfg.TagByHand:
			return "tag go / hold", true
		case c.Tag == "go":
			return "flip to hold", true
		case c.Tag == "hold":
			return "flip to go", true
		}
		return "why untagged", true
	}
	return "", false
}
