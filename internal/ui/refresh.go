package ui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// refreshResult is what the worker hands back.
type refreshResult struct {
	started     float64
	allPRs      []*model.PR
	issues      []*model.Issue
	ci          map[model.Ident]model.CICluster
	warn        string
	wfStates    map[string]workflow.State
	fortress    map[model.Repo]ghapi.FortressData
	hasFortress bool
	detail      any
	detailErr   string
	detailID    model.Ident // the detail the worker read (detailErr names it)
	keepCI      bool        // CI met the rate limit: the last clusters stay
	orgShort    bool        // the org search fell short: the next refresh reads the requested repos beside it
	err         string
	retryAt     time.Time
}

type refreshDoneMsg struct{ out *refreshResult }

// refreshListMsg is the first load's list, sent as soon as it is read:
// the workflows, CI and the fortress arrive with refreshDoneMsg.
type refreshListMsg struct {
	allPRs []*model.PR
	issues []*model.Issue
}

// clonePRList copies the PRs (and their Ext maps) so the UI goroutine
// can draw them while the worker annotates the originals.
func clonePRList(in []*model.PR) []*model.PR {
	out := make([]*model.PR, len(in))
	for i, p := range in {
		c := *p
		c.Ext = maps.Clone(p.Ext)
		out[i] = &c
	}
	return out
}

// applyList lands the first load's list while the rest of the refresh
// runs: rows and the cascade now, workflow sections when it lands. Until
// then listOnly holds the keys that act (a workflow may own them).
func (m *Model) applyList(msg refreshListMsg) {
	if m.loaded {
		return // a refresh already landed whole
	}
	m.loaded = true
	m.listOnly = true
	m.allPRs = msg.allPRs
	m.issues = msg.issues
	m.refilter()
	m.noteDeltas()
}

// refreshDue reports whether the auto-refresh clock ran out.
func (m *Model) refreshDue() bool { return fx.Now() >= m.nextRefreshAt }

// refresh kicks off a background refresh; the UI keeps running and the
// result is applied by applyRefresh on a later tick. again=true: if a
// refresh is already in flight, run another as soon as it lands (its
// data predates whatever the caller just did).
func (m *Model) refresh(again bool) {
	// honor a GitHub-imposed backoff: retrying while rate-limited keeps
	// the token pinned at the wall (and extends secondary-limit penalties)
	if m.backoff.RateLimitWait(clock.Now()) > 0 {
		return
	}
	if m.refreshing {
		if again {
			m.refreshAgain = true
		}
		return
	}
	var detailRepo model.Repo
	detailNumber := 0
	detailKind := m.detailKind
	var detailListed *model.PR
	switch d := m.detail.(type) {
	case *model.PR:
		detailRepo, detailNumber = m.repoOf(d), d.Number
		if l := m.detailListed; l != nil {
			// the worker's own copy: a pending write may edit the row
			c := *l
			c.Ext = maps.Clone(l.Ext)
			detailListed = &c
		}
	case *model.Issue:
		detailRepo, detailNumber = m.repoOf(d), d.Number
	}
	started := fx.Now()
	flushCI := m.ciFlush
	m.ciFlush = false
	wantFortress := m.fortress != nil && m.fortress.wanted
	m.refreshing = true
	m.lastRefresh = started
	m.nextRefreshAt = started + m.refreshEvery()
	gh, repos, requested, wf, ctx := m.gh, m.repos, m.requested, m.wf, m.ctx
	openFirst, firstTier := m.cfg.OpenFirstTier(), ""
	if len(openFirst) > 0 {
		firstTier = m.cfg.Promote.First()
	}
	ci, ahead, noRev, me := m.ci, m.ahead, m.noReview, m.me
	orgs := m.cfg.Reviews.RequestedOrgs
	orgShortLast := m.orgShort
	firstLoad := !m.loaded
	// one Shared per refresh: two readers of the same URL (two workflows
	// reading one compare) cost one request
	ctx = ghapi.WithShared(ctx)
	src := "refresh"
	if m.pulledIn {
		// a workflow pulled this refresh in ahead of refresh_secs
		src = "refresh(pulled)"
	}
	m.pulledIn = false
	ctx = ghapi.WithSource(ctx, src)
	go func() {
		out := &refreshResult{started: started}
		var running *workflow.Refreshing
		defer func() {
			if r := recover(); r != nil {
				// the worker must never die silently
				out.err = fmt.Sprintf("refresh failed: %v", r)
			}
			if running != nil && out.err != "" {
				running.Abort() // the list failed: Finish never ran
			}
			m.send(refreshDoneMsg{out})
		}()
		if flushCI {
			ci.Reset() // re-check settled CI, and re-try repos whose token was fixed
			wf.Flush() // and the workflows' settled runs (a re-run reopens one)
		}
		// the workflows that read their own repos start now, beside the
		// list reads; the rest wait for the list (Finish)
		running = wf.Start(ctx, gh, repos)
		// the list, my review requests and the open first-tier PRs side
		// by side
		var (
			results    map[model.Repo]ghapi.ListResult
			rq, op, og ghapi.ListResult
			err        error
			rqErr      error
			opErr      error
			ogErr      error
			lists      sync.WaitGroup
			wantOpenTo = len(requested) > 0 && len(openFirst) > 0
		)
		lists.Add(1)
		// each read on its own goroutine, out of reach of the worker's
		// recover: a panic is that read's error
		go func() {
			defer lists.Done()
			defer workflow.Recover(&err)
			results, err = gh.ListOpen(ctx, repos)
		}()
		// the requested repos' own search only when the org search
		// doesn't cover them all, or when it fell short last refresh (it
		// likely does again: read beside it, not after); else only if it
		// falls short now (below)
		orgsCover := ownersCovered(requested, orgs)
		rqRead := len(requested) > 0 && (!orgsCover || orgShortLast)
		if rqRead {
			lists.Add(1)
			go func() {
				defer lists.Done()
				defer workflow.Recover(&rqErr)
				rq, rqErr = gh.ListRequested(ctx, requested)
			}()
		}
		if len(orgs) > 0 {
			lists.Add(1)
			go func() {
				defer lists.Done()
				defer workflow.Recover(&ogErr)
				// the repos read in full are left out; a requested repo's
				// PRs come back from both reads and are de-duped below
				og, ogErr = gh.ListRequestedOrgs(ctx, orgs, repos)
			}()
		}
		if wantOpenTo {
			lists.Add(1)
			go func() {
				defer lists.Done()
				defer workflow.Recover(&opErr)
				op, opErr = gh.ListOpenInto(ctx, openFirst, firstTier)
			}()
		}
		lists.Wait()
		ogShort := og.Capped || og.Partial || (ogErr != nil && !ghapi.IsRateLimit(ogErr))
		out.orgShort = ogShort
		if len(requested) > 0 && orgsCover && ogShort && !rqRead {
			// the org search left PRs out (it hit its page, or one of its
			// searches failed) or failed whole: the requested repos are
			// read on their own after all
			func() {
				defer workflow.Recover(&rqErr)
				rq, rqErr = gh.ListRequested(ctx, requested)
			}()
		}
		if err != nil {
			out.err = err.Error()
			if e, ok := ghapi.AsError(err); ok && e.IsRateLimit() {
				out.retryAt = e.RetryAt
			}
			return
		}
		var warns []string
		for _, repo := range repos {
			r := results[repo]
			if r.Err != nil {
				warns = append(warns, fmt.Sprintf("%s: %s", repo.Name, r.Err))
				continue
			}
			out.allPRs = append(out.allPRs, r.PRs...)
			out.issues = append(out.issues, r.Issues...)
			for _, n := range r.Notes {
				if len(repos) > 1 {
					n = repo.Name + ": " + n
				}
				warns = append(warns, n)
			}
		}
		if len(requested) > 0 {
			// the repos listed for my review requests only: their PRs
			// join the list (a PR the repo list already read is skipped)
			if rqErr != nil {
				if e, ok := ghapi.AsError(rqErr); ok && e.IsRateLimit() {
					out.err, out.retryAt = rqErr.Error(), e.RetryAt
					return
				}
				warns = append(warns, "requested repos: "+rqErr.Error())
			} else {
				have := make(map[model.Ident]bool, len(out.allPRs))
				for _, p := range out.allPRs {
					have[p.Ident()] = true
				}
				for _, p := range rq.PRs {
					if !have[p.Ident()] {
						have[p.Ident()] = true
						out.allPRs = append(out.allPRs, p)
					}
				}
				warns = append(warns, rq.Notes...)
				if wantOpenTo {
					// promote's first_tier_reviews = "open": every open PR
					// into the first tier joins, whoever opened it and
					// whether or not a review was requested, GitHub Apps
					// (dependabot) aside; an agent's account is a person
					// here even when [bots] lists it
					if opErr != nil {
						if e, ok := ghapi.AsError(opErr); ok && e.IsRateLimit() {
							out.err, out.retryAt = opErr.Error(), e.RetryAt
							return
						}
						warns = append(warns, "open "+firstTier+" PRs: "+opErr.Error())
					} else {
						for _, p := range op.PRs {
							if !have[p.Ident()] && !p.Author.IsApp() {
								have[p.Ident()] = true
								out.allPRs = append(out.allPRs, p)
							}
						}
						warns = append(warns, op.Notes...)
					}
				}
			}
		}
		if len(orgs) > 0 {
			// my review requests anywhere in the organizations: a repo
			// nobody listed still shows the PR that asks for me
			if ogErr != nil {
				if e, ok := ghapi.AsError(ogErr); ok && e.IsRateLimit() {
					out.err, out.retryAt = ogErr.Error(), e.RetryAt
					return
				}
				warns = append(warns, "requested orgs: "+ogErr.Error())
			} else {
				have := make(map[model.Ident]bool, len(out.allPRs))
				for _, p := range out.allPRs {
					have[p.Ident()] = true
				}
				for _, p := range og.PRs {
					if !have[p.Ident()] {
						have[p.Ident()] = true
						out.allPRs = append(out.allPRs, p)
					}
				}
				warns = append(warns, og.Notes...)
			}
		}
		sort.SliceStable(out.allPRs, func(i, j int) bool {
			return out.allPRs[i].CreatedAt.Before(out.allPRs[j].CreatedAt)
		})
		sort.SliceStable(out.issues, func(i, j int) bool {
			return out.issues[i].UpdatedAt.After(out.issues[j].UpdatedAt)
		})
		if firstLoad {
			// the first load shows the list now; the workflows, CI and the
			// rest follow when the whole refresh lands. Copies, because the
			// worker goes on annotating these PRs.
			m.send(refreshListMsg{allPRs: clonePRList(out.allPRs), issues: append([]*model.Issue(nil), out.issues...)})
		}
		// the workflows that read the list start now; everything else
		// the list unlocks runs beside them: no read waits on a workflow
		// it doesn't need (the slowest, promote, holds up nothing but
		// its own rows)
		running.Continue(out.allPRs, out.issues)
		var (
			side     sync.WaitGroup
			aheadKey []string
			rules    map[blockedBranch]model.BranchRules
			now      = clock.Now()
			fetch    = gh.WorkflowRuns
			ciCtx    = ghapi.WithSource(ctx, "ci")
			wfNames  = wf.Names()
			parts    = make([]ciPart, 1+len(wfNames))
			fort     map[model.Repo]ghapi.FortressData
			fortErr  error
			detail   any
			derr     error
		)
		parts[0].prs = out.allPRs
		run := func(f func(), errp *error) {
			side.Add(1)
			go func() {
				defer side.Done()
				if errp != nil {
					defer workflow.Recover(errp)
				} else {
					defer func() { _ = recover() }() // advisory: a panic is nothing read
				}
				f()
			}()
		}
		// these only read the PRs (the workflows and Finish write them,
		// after): the counts and reasons are set once everything is in
		run(func() { aheadKey = ahead.read(ghapi.WithSource(ctx, "ahead"), gh, out.allPRs, me) }, nil)
		run(func() { rules = readBlocked(ghapi.WithSource(ctx, "blocked"), gh, out.allPRs) }, nil)
		// read's verdicts wait for veto: the screen keeps the last ones
		var noRevVerdict map[string]bool
		run(func() { noRevVerdict = noRev.read(ghapi.WithSource(ctx, "noreview"), gh, out.allPRs, repos) }, nil)
		// the list's CI, and each workflow's own PRs' (the releases) as
		// soon as that workflow is done
		run(func() { parts[0].read(ciCtx, ci, now, fetch) }, &parts[0].err)
		for i, name := range wfNames {
			p := &parts[i+1]
			run(func() {
				if st, ok := running.Await(name); ok {
					if c, ok := st.(workflow.CIProvider); ok && c != nil {
						p.prs = c.CIPRs()
						p.read(ciCtx, ci, now, fetch)
					}
				}
			}, &p.err)
		}
		if wantFortress {
			run(func() { fort, fortErr = gh.Fortress(ctx, repos) }, &fortErr)
		}
		if detailNumber != 0 {
			run(func() {
				if detailKind == "issue" {
					detail, derr = gh.IssueDetail(ctx, detailRepo, detailNumber)
				} else {
					detail, derr = fetchPRDetail(ghapi.WithSource(ctx, "detail"), gh, wf, detailRepo, detailNumber, detailListed)
				}
			}, &derr)
		}
		side.Wait()
		states, wfWarns, wfErr := running.Finish(out.allPRs, out.issues)
		running = nil
		out.wfStates = states
		warns = append(warns, wfWarns...)
		if e, ok := ghapi.AsError(wfErr); ok && e.IsRateLimit() {
			// the list landed; only the workflows hit the wall, so the
			// list shows and the next refresh waits for the window
			out.retryAt = e.RetryAt
			warns = append([]string{"rate limited — workflow data paused until " + e.RetryAt.Local().Format("15:04:05")}, warns...)
		}
		ahead.apply(out.allPRs, aheadKey)
		applyBlocked(out.allPRs, rules)
		noRev.veto(out.allPRs, noRevVerdict) // GitHub's blocks have the last word
		// one CI cache for the review PRs and the PRs the workflows
		// contribute (releases), pruned to the shas read this refresh
		ciWarn, err := ciLand(ci, parts, out)
		if e, ok := ghapi.AsError(err); ok && e.IsRateLimit() {
			// the list and the workflows are read: they land, the last
			// CI stays on screen, and the next refresh waits for the
			// window (failing the whole refresh here would leave the
			// first load's keys held until the wall lifts)
			out.keepCI = true
			if e.RetryAt.After(out.retryAt) {
				out.retryAt = e.RetryAt
			}
			warns = append([]string{"rate limited — CI paused until " + e.RetryAt.Local().Format("15:04:05")}, warns...)
		} else if err != nil {
			out.err = err.Error()
			return
		}
		if ciWarn != "" {
			warns = append([]string{"degraded: " + ciWarn}, warns...)
		}
		if wantFortress {
			if fortErr != nil {
				if e, ok := ghapi.AsError(fortErr); ok && e.IsRateLimit() && e.RetryAt.After(out.retryAt) {
					out.retryAt = e.RetryAt // the map waits; the rest lands
				}
				warns = append(warns, "fortress: "+fortErr.Error())
			} else {
				out.fortress, out.hasFortress = fort, true
			}
		}
		out.warn = strings.Join(warns, "; ")
		if detailNumber != 0 {
			out.detailID = model.Ident{Repo: detailRepo, Number: detailNumber}
			if derr != nil {
				if e, ok := ghapi.AsError(derr); ok && e.IsRateLimit() {
					out.err, out.retryAt = derr.Error(), e.RetryAt
					return
				}
				// the list refreshed fine; don't throw it away
				out.detailErr = derr.Error()
			} else {
				out.detail = detail
			}
		}
	}()
}

// ciPart is one part of a refresh's CI pass: the list's PRs, or one
// workflow's, read as soon as they are known.
type ciPart struct {
	prs      []*model.PR
	clusters []model.CICluster
	warn     string
	live     map[string]bool
	err      error
}

// read is the part's CI (AnnotatePart: the cache is pruned once, by
// ciLand).
func (p *ciPart) read(ctx context.Context, ci *ghapi.CIFallback, now time.Time, fetch ghapi.RunsFunc) {
	if len(p.prs) == 0 {
		return
	}
	p.clusters, p.warn, p.live, p.err = ci.AnnotatePart(ctx, now, p.prs, fetch)
}

// ciLand puts every part's clusters on the result (a workflow's PRs
// carry theirs in Ext, for its renderers), prunes the cache to the shas
// read, and returns the first warning in part order. The first error
// (only ever a rate limit) leaves the clusters off: the last ones stay.
func ciLand(ci *ghapi.CIFallback, parts []ciPart, out *refreshResult) (string, error) {
	for _, p := range parts {
		if p.err != nil {
			return "", p.err
		}
	}
	out.ci = map[model.Ident]model.CICluster{}
	live := map[string]bool{}
	warn := ""
	for i, p := range parts {
		for j, pr := range p.prs {
			if j >= len(p.clusters) {
				break
			}
			out.ci[pr.Ident()] = p.clusters[j]
			if i > 0 {
				pr.Set(workflow.CIKey, p.clusters[j]) // a workflow's PR: its renderers read Ext
			}
		}
		maps.Copy(live, p.live)
		if warn == "" {
			warn = p.warn
		}
	}
	ci.Prune(live)
	return warn, nil
}

// ownersCovered reports whether every requested repo's owner is one of
// the requested orgs: the org search then finds their PRs too, and the
// requested repos need no search of their own.
func ownersCovered(requested []model.Repo, orgs []string) bool {
	if len(orgs) == 0 {
		return false
	}
	for _, r := range requested {
		if !slices.ContainsFunc(orgs, func(o string) bool { return strings.EqualFold(o, r.Owner) }) {
			return false
		}
	}
	return true
}

// pruneInView keeps the session's per-PR memory to what is in view (the
// list, the workflows' PRs, the open detail): the approvals given here
// and the deploys D read.
func (m *Model) pruneInView() {
	states := make(map[string]workflow.State, len(m.wfState))
	for k, v := range m.wfState {
		states[k] = v
	}
	ids := map[model.Ident]bool{}
	deps := map[string]bool{}
	note := func(p *model.PR) {
		if p == nil {
			return
		}
		ids[p.Ident()] = true
		if sha := mergeSHA(p); sha != "" {
			deps[deploys.Key(m.repoOf(p), sha)] = true
		}
	}
	for _, p := range m.allPRs {
		note(p)
	}
	for _, p := range m.wf.CIPRs(states) {
		note(p)
	}
	if p, ok := m.detail.(*model.PR); ok {
		note(p)
	}
	note(m.detailListed)
	for id := range m.approvedByMe {
		if !ids[id] {
			delete(m.approvedByMe, id)
		}
	}
	m.deployCache.Prune(deps)
}

// fetchPRDetail is the detail query plus the workflows' enrichment; the
// PR carries its repo. A free function so the worker needs no model.
func fetchPRDetail(ctx context.Context, gh ghapi.Client, wf *workflow.Set, repo model.Repo, number int, listed *model.PR) (*model.PR, error) {
	pr, err := gh.PRDetail(ctx, repo, number)
	if err != nil {
		return nil, err
	}
	pr.Repo = repo
	wf.EnrichDetail(ctx, gh, pr, listed)
	return pr, nil
}

// fetchPRDetail is the action goroutine's form (gh and wf never change).
func (m *Model) fetchPRDetail(ctx context.Context, repo model.Repo, number int, listed *model.PR) (*model.PR, error) {
	return fetchPRDetail(ctx, m.gh, m.wf, repo, number, listed)
}

// applyRefresh lands a worker result on the UI goroutine.
func (m *Model) applyRefresh(out *refreshResult) {
	m.refreshing = false
	if out.err != "" {
		if m.listOnly {
			// the first load's list is up but its workflows never landed:
			// the keys that act stay held (a workflow may own them), and
			// now say why and what brings them back
			m.listOnlyErr = out.err
		}
		m.fail(out.err)
		m.refreshErrSeq = m.msgSeq
		now := clock.Now()
		until := m.backoff.Fail(now, out.retryAt)
		if out.retryAt.IsZero() {
			if t := fx.Now() + until.Sub(now).Seconds(); t < m.nextRefreshAt {
				m.nextRefreshAt = t
			}
		} else {
			m.holdSeq = m.msgSeq // the hold says it better than the error
		}
	} else {
		// a clean refresh means the wall has lifted, unless a workflow
		// just hit it (retryAt set with the list still delivered)
		m.backoff.OK()
		if !out.retryAt.IsZero() {
			m.backoff.RateLimit(out.retryAt)
			m.holdSeq = m.msgSeq
		}
		m.loaded = true
		// the list-only pass already cascaded the rows in: this one only
		// takes the baseline, so the workflow rows don't glint as new
		m.fullyLoaded = true
		m.sigQuiet = m.listOnly
		m.listOnly, m.listOnlyErr = false, ""
		m.allPRs = out.allPRs
		m.issues = out.issues
		m.prunePending(out.started) // refilter lays the rest over the rows
		if !out.keepCI {
			m.ciClusters = out.ci
		}
		seq := m.msgSeq
		m.wf.ApplyAll(m, out.wfStates)
		m.orgShort = out.orgShort
		// after ApplyAll: a workflow that gave no state this time keeps
		// its last one, and its PRs stay in view
		m.pruneInView()
		// a workflow that spoke while applying (a release landed, or
		// FAILED) keeps its message over this pass's own
		spoke := m.msgSeq != seq
		m.refreshSeq++
		m.wf.Polled(pollClock())
		m.schedulePoll() // the refresh re-derived everything a poll watches
		if out.hasFortress && m.fortress != nil {
			m.fortress.data = out.fortress
		}
		m.refilter()
		if m.msgSeq == m.refreshErrSeq {
			// a refresh's own error is over (nothing was said since); an
			// action's stays until a newer message or a key: the refresh
			// the action set off lands right after its error
			m.errText = ""
		}
		// a restart's place outranks the head of "your turn" (until a
		// key places it, refilter keeps the cursor on that head)
		m.applyRestore()
		// the listed PR behind an open detail follows the fresh list, so
		// cards and the header icon read this refresh's data; one that
		// left the list keeps its last copy (nothing newer exists)
		if m.detailListed != nil {
			want := m.detailListed.Ident()
			for _, r := range m.rows {
				if p, ok := r.Item.(*model.PR); ok && p.Ident() == want {
					m.detailListed = p
					break
				}
			}
		}
		// only when this refresh set off AFTER the detail was last fetched
		// by hand: an older result must not replace newer data
		if out.detail != nil {
			if id, ok := m.identOf(out.detail); ok {
				m.dcache.put(id, out.detail, out.started)
			}
		}
		if out.detail != nil && m.detail != nil && sameItem(out.detail, m.detail) && out.started >= m.detailLoadedAt {
			m.detail = out.detail
			m.sawDetail()
			m.detailLoadedAt = out.started
			m.detailPartial = false
			m.detailHeld = false
			m.detailVer++
		}
		if out.detailErr != "" && m.detail != nil {
			// the item the worker read, which may not be the one open now
			// (not fail: an action's spinner is back once the error goes)
			m.errText = fmt.Sprintf("couldn't refresh %s: %s", m.where(out.detailID.Repo, out.detailID.Number), out.detailErr)
			m.errAt = fx.Now()
			m.lastMsg = m.errText
			m.msgSeq++
			m.refreshErrSeq = m.msgSeq
		}
		m.warn = out.warn
		if note := m.governNote(); note != "" {
			m.pollWarn(note) // the budget holds the cadence back: said, not silent
		}
		m.caughtUp = false
		m.lastRefreshWall = m.wallNow().Format("15:04:05")
		// a generation, not the wall second: two refreshes in one second
		// with the same counts must still rebuild the fortress
		m.refreshGen++
		m.refreshStamp = fmt.Sprintf("%d|%d|%d", m.refreshGen, len(m.allPRs), len(m.issues))
		m.noteDeltas()
		nextUp := m.statusKind == "next" && m.status != "" && fx.Now()-m.statusAt < fx.ToastSecs
		if m.manualPending && m.errText == "" && !spoke && !nextUp {
			m.ok("refreshed at " + m.wallNow().Format("15:04:05 MST")) // the zone, as the header clock says it
		}
		m.manualPending = false
	}
	if m.refreshAgain {
		m.refreshAgain = false
		m.refresh(false)
	}
}

func sameItem(a, b any) bool {
	switch x := a.(type) {
	case *model.PR:
		y, ok := b.(*model.PR)
		return ok && x.Ident() == y.Ident()
	case *model.Issue:
		y, ok := b.(*model.Issue)
		return ok && x.Ident() == y.Ident()
	}
	return false
}

// detailRef is "#N"/"repo#N" of the open detail.
func (m *Model) detailRef() string {
	switch d := m.detail.(type) {
	case *model.PR:
		return m.where(m.repoOf(d), d.Number)
	case *model.Issue:
		return m.where(m.repoOf(d), d.Number)
	}
	return ""
}

// ciOf is a PR's CI cluster from the last refresh.
func (m *Model) ciOf(pr *model.PR) (model.CICluster, bool) {
	c, ok := m.ciClusters[pr.Ident()]
	return c, ok
}

// noteDeltas marks what this refresh changed, for the eye: the first
// load cascades the list in; later, a new PR or issue glints gold in the
// gutter with its number pulsing, an updated one pulses, and a check that
// just started failing flashes.
func (m *Model) noteDeltas() {
	sig := map[model.Ident]sigEntry{}
	for _, p := range m.allPRs {
		c, _ := m.ciOf(p)
		sig[p.Ident()] = sigEntry{p.UpdatedAt, len(c.Failed) > 0}
	}
	for _, i := range m.issues {
		sig[i.Ident()] = sigEntry{i.UpdatedAt, false}
	}
	for _, r := range m.rows {
		if r.Kind == "header" || r.Kind == "pr" || r.Kind == "issue" {
			continue
		}
		if p, ok := r.Item.(*model.PR); ok {
			c, _ := m.ciOf(p)
			sig[p.Ident()] = sigEntry{p.UpdatedAt, len(c.Failed) > 0}
		}
	}
	old := m.sig
	m.sig = sig
	if m.sigQuiet {
		m.sigQuiet = false
		return
	}
	if old == nil {
		if _, splash := m.fx.Elapsed("splash"); !splash { // else endSplash does
			m.startCascade()
		}
		return
	}
	for n, e := range sig {
		o, had := old[n]
		if !had {
			m.fx.Start("new:"+identKey(n), 2.0, nil)
			continue
		}
		if !e.updated.Equal(o.updated) {
			m.fx.Start("upd:"+identKey(n), 1.2, nil)
		}
		if e.failing && !o.failing {
			m.fx.Start("cifail:"+identKey(n), 1.6, nil)
		}
	}
}

func identKey(n model.Ident) string { return n.String() }

// manualRefresh is the 'r' key: refresh now, but if GitHub has us in a
// rate-limit backoff, say so instead of silently doing nothing.
func (m *Model) manualRefresh() {
	if wait := int(m.backoff.RateLimitWait(clock.Now()).Seconds()); wait > 0 {
		m.notice(fmt.Sprintf("rate limited — refresh held %ds; resumes when GitHub's window resets", wait))
		return
	}
	m.setStatus("refreshing...")
	m.ciFlush = true // re-check settled CI too (e.g. a re-run)
	m.manualPending = true
	m.refresh(true)
}
