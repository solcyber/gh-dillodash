// Package releasepr is the application-release workflow: in every repo a
// release ruleset applies to, production is an open PR into the
// production branch from release/<date> (the go-tagged cut on the staging
// branch) or hotfix/<slug>. An approving review queues it for the
// maintenance window when one is enabled; a "<release-now command>
// "<reason>"" comment from an approver releases it at once (a hotfix is
// an emergency by definition). The release job merges it at its slot
// (the push to production is the deploy); M merges by hand only when the
// release-now dispatch can't run, or with no window at all. D approves
// the environment deployments that wait on the merge commit.
//
// The workflow adds a "releases (N)" section with one synthetic "stage"
// row per repo (what the staging branch carries ahead of production, by
// tag), takes over the a key on release PRs, gates M and D through the
// core's hooks, and adds a release card to the detail view.
package releasepr

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// Name is the workflow's registry and state name.
const Name = "release_pr"

// WindowName is the maintenance window workflow's name, looked up for
// the night a queued release joins.
const WindowName = "maintenance_window"

// Chip labels the workflow adds to the generic ones.
const (
	LabelNeeds = "needs approval"
	// LabelOther is an open PR into production whose branch is neither
	// release/* nor hotfix/*: listed so nothing reaches production
	// unseen, never offered for approval or merge.
	LabelOther = "not a release"
)

// Kinds of a release PR by head branch.
const (
	KindRelease = "release"
	KindHotfix  = "hotfix"
	KindOther   = "other"
)

// Row kinds the workflow defines.
const (
	RowRelease = "release"
	RowStage   = "stage"
)

// Ext keys the workflow writes on a PR.
const (
	ExtRel    = "rel"          // *Info
	ExtDeploy = "deploy"       // deploys.State (the core writes it too, after D)
	ExtCI     = workflow.CIKey // model.CICluster, written by the core (rollup or Actions fallback)
	ExtIcon   = "icon"         // "release" | "hotfix" (the detail header icon)
)

// mergeable are the GitHub mergeStateStatus values M accepts (UNKNOWN:
// GitHub has not computed it yet; the merge call itself still refuses a
// blocked PR).
var mergeable = map[string]bool{"CLEAN": true, "HAS_HOOKS": true, "UNSTABLE": true, "UNKNOWN": true, "": true}

// Info is what the workflow knows about a release PR (pr.Get("rel")).
type Info struct {
	Kind      string // release | hotfix | other
	Repo      string // the repo's short name
	MergedSHA string // the sha M got back this session, when GraphQL has none yet
}

// Units is what the staging branch carries ahead of production: one
// unit per staging PR, counted by its go/hold tag.
type Units struct {
	Ahead     int
	Units     int
	Go        int
	Hold      int
	Untagged  int
	Truncated bool // the compare page was shorter than ahead_by
	// GoPastCut is the go units newer than the open release's head (the
	// cut), when Cut is set and that head is on the staging chain: with
	// the release approved they wait for the next cut.
	GoPastCut int
	Cut       string // the open release's head the count is against ("" = not counted)
}

// Stage is a repo's synthetic stage row.
type Stage struct {
	Repo  model.Repo
	Units *Units // nil when the tips were not read
	// Since is what merged below production since the open release was
	// cut (or, with no release open yet, since its lease began); nil
	// without either, without a first tier, or without a read.
	Since *SinceCut
	// Lease is who is running this repo's release, when an issue says so.
	Lease *Lease
}

// SinceCut is what happened below production after a release was cut:
// the PRs merged into the first tier and into staging since, and whether
// the two branches hold the same content.
type SinceCut struct {
	Release int       // the open release PR the cut belongs to; 0 when the moment is a lease's start
	At      time.Time // the cut (when the release head landed on staging), or the lease's start
	Tier    string    // the first tier's branch name
	ghapi.Since
}

// staleStage is a last-good stage row put back after a failed read: its
// units stand (a warning says they are old), but what merged since the
// cut is dropped, because a count that silently stopped moving is worse
// than none.
func staleStage(s *Stage) *Stage {
	if s == nil || (s.Since == nil && s.Lease == nil) {
		return s
	}
	cp := *s
	cp.Since, cp.Lease = nil, nil
	return &cp
}

// Ident identifies the stage row across refreshes.
func (s *Stage) Ident() model.Ident { return model.Ident{Repo: s.Repo, Number: 0} }

// State is one refresh's result: the release PRs of every enrolled
// repo (each annotated with ExtRel, ExtCI and, when merged, ExtDeploy),
// a stage row per repo, and the repos that answered.
type State struct {
	Releases []*model.PR
	Stages   []*Stage
	Repos    []model.Repo
	Warnings []string

	queuedLabel      string
	scheduledLabel   string    // the window's scheduled label, for ScheduledForWindow
	queuesByApproval bool      // approval_queues_for_window with the window on: a review queues
	w                *Workflow // the tracker, for inFlight
	byIdent          map[model.Ident]*model.PR
}

var (
	_ workflow.QueuedProvider = (*State)(nil)
	_ workflow.CIProvider     = (*State)(nil)
	_ workflow.DeployProvider = (*Workflow)(nil)
)

// CIPRs hands the releases to the core's CI pass, so a release row gets
// the Actions fallback when the token cannot read the check rollup, the
// same as a review PR (#5).
func (s *State) CIPRs() []*model.PR {
	if s == nil {
		return nil
	}
	return s.Releases
}

// ProvidesDeploys: merged releases wait on environment approvals.
func (w *Workflow) ProvidesDeploys() bool { return true }

// QueuedForWindow lists the releases queued for the maintenance window,
// for the window workflow to list under their night: those carrying the
// window's queued label, and, with approval_queues_for_window, those an
// approving review queues (the conductor labels nothing before the
// freeze: the review is the queue signal).
func (s *State) QueuedForWindow() []*model.PR {
	if s == nil || (s.queuedLabel == "" && !s.queuesByApproval) {
		return nil
	}
	now := clock.Now()
	var out []*model.PR
	for _, p := range s.Releases {
		if queuedFor(p, s.w.kindOf(p), s.queuedLabel, s.queuesByApproval, now) && !s.w.inFlight(p) {
			out = append(out, p)
		}
	}
	return out
}

// inFlight reports a release the tracker is following past its slot
// (dispatched, or running): it belongs in the releases section with its
// rail, not under the night. A scheduled one, or one waiting for its
// slot, still sits under the night; a finished one is queued again by
// its standing approval, as the conductor would.
func (w *Workflow) inFlight(pr *model.PR) bool {
	if w == nil {
		return false
	}
	p, ok := w.progressOf(pr)
	return ok && !p.Terminal && p.Phase != PhaseScheduled && p.Phase != PhaseWaitingSlot
}

// kindOf is the release's kind: the refresh's reading, else its branch.
func (w *Workflow) kindOf(pr *model.PR) string {
	if i := InfoOf(pr); i != nil && i.Kind != "" {
		return i.Kind
	}
	if w == nil {
		return ""
	}
	return w.Kind(pr)
}

// approvalQueueAge is how long an approving review keeps a release
// queued: the conductor's three nights; older, it asks for a fresh one.
const approvalQueueAge = 72 * time.Hour

// queuedFor reports a release queued for the window: by the queued label,
// or by an approving review when byApproval is set (an open, non-draft
// release, never a hotfix, with an APPROVED review no older than three
// nights; a review with no submittedAt counts).
func queuedFor(pr *model.PR, kind, queuedLabel string, byApproval bool, now time.Time) bool {
	if queuedLabel != "" && pr.Labels.Has(queuedLabel) {
		return true
	}
	if !byApproval || pr.IsDraft || kind != KindRelease || (pr.State != "" && pr.State != "OPEN") {
		return false
	}
	return approvedWithin(pr, now, approvalQueueAge)
}

// approvedWithin reports an APPROVED review submitted within age of now
// (age 0: at any time); a review with no submittedAt counts.
func approvedWithin(pr *model.PR, now time.Time, age time.Duration) bool {
	for _, r := range pr.Opinions.Nodes {
		if r.State == "APPROVED" && (age == 0 || r.SubmittedAt.IsZero() || now.Sub(r.SubmittedAt) <= age) {
			return true
		}
	}
	return false
}

// Find returns the listed release PR with that identity, or nil.
func (s *State) Find(id model.Ident) *model.PR {
	if s == nil {
		return nil
	}
	return s.byIdent[id]
}

func (s *State) index() {
	s.byIdent = make(map[model.Ident]*model.PR, len(s.Releases))
	for _, p := range s.Releases {
		s.byIdent[p.Ident()] = p
	}
}

// lastGood is a repo's rows from its last successful read.
type lastGood struct {
	rows  []*model.PR
	stage *Stage
	at    string // "HH:MM"
}

type stageCached struct {
	prod, stage string
	compare     ghapi.CompareResult
}

type seenKey struct {
	repo, sha, env string
}

// Workflow is the release workflow.
type Workflow struct {
	workflow.Base
	cfg *config.ReleasePRConfig
	// follow is what the poll follows: merged releases whose deploy moves
	// on its own (deployfollow.go), snapshot on the UI goroutine (mu)
	follow    []followJob
	win       *config.MaintenanceWindowConfig // nil: no window, M merges whenever GitHub allows
	window    workflow.Workflow               // the window workflow when enabled
	org       string
	nowRE     *regexp.Regexp
	refusedRE *regexp.Regexp    // the dispatcher's refusal of the command
	bots      config.BotsConfig // who may post the release job's outcome comment
	deploy    deploys.Cache

	// worker goroutine only
	repoCache  []model.Repo
	repoAt     time.Time
	repoRetry  time.Time // a failed discovery is not tried again before
	repoWarn   string    // what the last discovery could not do ("" when whole)
	last       map[model.Repo]lastGood
	stageCache map[model.Repo]stageCached // under stageMu: the stage reads run side by side
	stageMu    sync.Mutex
	sinceCache map[model.Repo]sinceCached // under stageMu
	first      string                     // the first tier's branch ([workflows.promote] tiers), "" when unknown
	firstRepos map[model.Repo]bool        // the repos that have that tier ([workflows.promote] repos)
	leaseRepo  model.Repo                 // where the lease issue lives: the manifest repo, else the first review repo

	mu   sync.Mutex
	cur  *State           // the last applied state (UI goroutine reads)
	seen map[seenKey]bool // deploy notices already given
	// the releases in flight (progress.go), and whether the manifest
	// repo's unreadable Actions were mentioned
	progress       map[model.Ident]*track
	infraOffSaid   bool
	manifestTarget model.Repo // where the apply runs are, as AfterApply last resolved it
	// enrolled is the release repos the last refresh read (nil before the
	// first one), so a can tell a release from its repo and branches
	// alone when no row carries its info
	enrolled []model.Repo
	// me is the viewer's login, as Apply last saw it: a release-now
	// command of theirs counts (isNowCommand)
	me string
}

var (
	_ workflow.Workflow = (*Workflow)(nil)
	_ workflow.Flusher  = (*Workflow)(nil)
)

func init() {
	workflow.Register(Name, func(ctx *workflow.Context) (workflow.Workflow, error) {
		if ctx == nil || ctx.Config == nil || ctx.Config.ReleasePR == nil {
			return nil, nil
		}
		return New(ctx), nil
	})
}

// New builds the workflow from the context's config (which must have
// ReleasePR set).
func New(ctx *workflow.Context) *Workflow {
	cfg := ctx.Config.ReleasePR
	w := &Workflow{
		cfg:        cfg,
		org:        cfg.Org,
		last:       map[model.Repo]lastGood{},
		stageCache: map[model.Repo]stageCached{},
		sinceCache: map[model.Repo]sinceCached{},
		seen:       map[seenKey]bool{},
		progress:   map[model.Ident]*track{},
		refusedRE:  refusedREFor(cfg.ReleaseNowCommand),
		bots:       ctx.Config.Bots,
	}
	if w.org == "" {
		if len(ctx.Repos) > 0 {
			w.org = ctx.Repos[0].Owner
		} else if len(ctx.Config.Reviews.Repos) > 0 {
			w.org = ctx.Config.Reviews.Repos[0].Owner
		}
	}
	if win := ctx.Get(WindowName); win != nil {
		w.window = win
		w.win = ctx.Config.MaintenanceWindow
	}
	// the first tier is the promote workflow's, when its staging branch
	// is this one's: without it nothing says where changes land first
	if p := ctx.Config.Promote; p != nil && len(p.Tiers) == 3 && p.Stage() == cfg.StagingBranch && p.First() != cfg.StagingBranch {
		w.first = p.First()
		w.firstRepos = map[model.Repo]bool{}
		for _, r := range p.Repos {
			w.firstRepos[r] = true
		}
	}
	if mw := ctx.Config.MaintenanceWindow; mw != nil && !mw.ManifestRepo.IsZero() {
		w.leaseRepo = mw.ManifestRepo
	} else if len(ctx.Config.Reviews.Repos) > 0 {
		w.leaseRepo = ctx.Config.Reviews.Repos[0]
	}
	w.nowRE = ReleaseNowRE(cfg.ReleaseNowCommand, cfg.ReleaseNowMinReason)
	w.deploy.StuckAfter = time.Duration(cfg.DeployStuckSecs) * time.Second
	w.deploy.NoRunnerAfter = time.Duration(cfg.NoRunnerAfterSecs) * time.Second
	w.deploy.IsBot = ctx.Config.Bots.IsBot
	w.deploy.AutoGrace = deploys.GraceOf(cfg.DeployAutoGraceSecs)
	w.deploy.SettledFor = deploys.SettledFor(time.Duration(ctx.Config.Display.RefreshSecs) * time.Second)
	return w
}

// Flush forgets the settled deploys (workflow.Flusher): r reads them
// again (a re-run reopens one).
func (w *Workflow) Flush() { w.deploy.Reset() }

// ReleaseNowRE is the grammar of a release-now comment: the command, a
// space, and a double-quoted reason of at least minLen characters with
// no quote or newline inside, nothing after.
func ReleaseNowRE(command string, minLen int) *regexp.Regexp {
	if command == "" {
		command = "/release-now"
	}
	if minLen < 1 {
		minLen = 1
	}
	return regexp.MustCompile(`^` + regexp.QuoteMeta(command) + fmt.Sprintf(` "([^"\r\n]{%d,})"\s*$`, minLen))
}

// Name is "release_pr".
func (w *Workflow) Name() string { return Name }

// Order places the releases section after the pull requests.
func (w *Workflow) Order() int { return 25 }

// Config is the workflow's config.
func (w *Workflow) Config() *config.ReleasePRConfig { return w.cfg }

// WindowEnabled reports whether the maintenance window workflow is on.
func (w *Workflow) WindowEnabled() bool { return w.win != nil }

// Current is the last applied state (nil before the first refresh).
func (w *Workflow) Current() *State {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cur
}

// ---- refresh (worker goroutine) ----

// ListFree: Refresh reads its own repos, not the list, so it starts
// beside the list reads.
func (w *Workflow) ListFree() bool { return true }

// Refresh reads every enrolled repo's release PRs, the stage summary
// per repo and the deploy state of each merged release. Anything but a
// rate limit degrades to a warning; a repo that fails keeps its last
// good rows.
func (w *Workflow) Refresh(ctx context.Context, gh ghapi.Client, _ []model.Repo, _ []*model.PR, _ []*model.Issue) (workflow.State, []string, error) {
	now := clock.Now()
	st := &State{w: w}
	if w.win != nil {
		st.queuedLabel = w.win.QueuedLabel
		st.scheduledLabel = w.win.ScheduledLabel
		st.queuesByApproval = w.cfg.ApprovalQueuesForWindow
	}
	// who is running which release, when an issue says so: one small
	// request, beside the release reads (the rows that show it wait for
	// both)
	var (
		leases     map[string]*Lease
		leaseNotes []string
		leaseErr   error
		leaseDone  = make(chan struct{})
	)
	go func() {
		defer close(leaseDone)
		defer workflow.Recover(&leaseErr)
		leases, leaseNotes, leaseErr = w.leases(ctx, gh, now)
	}()
	var warns []string
	// limited is the first rate limit a stage or deploy read hit. Every
	// repo's reads are in hand by then, so the rows still assemble (a
	// refused stage read keeps the repo's last stage row, a refused
	// deploy read its last deploy state); the refresh backs off after.
	var limited error
	names, warn := w.repoNames(ctx, gh, now)
	if warn != "" {
		warns = append(warns, warn)
	}
	if names != nil {
		w.mu.Lock()
		w.enrolled = append([]model.Repo(nil), names...)
		w.mu.Unlock()
	}
	data := map[model.Repo]ghapi.ReleaseRepo{}
	if len(names) > 0 {
		var err error
		data, err = gh.ReleasePRs(ctx, names, w.cfg.ProductionBranch, w.cfg.StagingBranch)
		if err != nil {
			<-leaseDone // never left reading behind the refresh
			return w.keepLast(st, warns, "releases", err)
		}
	}
	<-leaseDone
	if leaseErr != nil {
		if ghapi.IsRateLimit(leaseErr) {
			// back off, as for the other reads, showing what we had
			return w.keepLast(st, warns, "release leases", leaseErr)
		}
		warns = append(warns, "release leases: "+leaseErr.Error())
	}
	warns = append(warns, leaseNotes...)
	// every repo's stage row side by side (the compare and the tags):
	// the loop below reads them in order
	type stageRead struct {
		stage    *Stage
		err      error
		sinceErr error // the since-the-cut read alone failed: the row stands without its tail
	}
	stages := make(map[model.Repo]stageRead, len(names))
	var stagesMu sync.Mutex
	var sg sync.WaitGroup
	slots := make(chan struct{}, stageWorkers)
	for _, repo := range names {
		info, ok := data[repo]
		if !ok || info.Err != nil || info.Archived {
			continue
		}
		sg.Add(1)
		go func() {
			defer sg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			var stage *Stage
			var err, sinceErr error
			func() {
				defer workflow.Recover(&err)
				cut := ""
				if rel, _ := w.cutOf(info.PRs); rel != nil {
					cut = rel.HeadRefOid
				}
				stage, err = w.stageSummary(ctx, gh, repo, info.ProdOid, info.StageOid, cut)
			}()
			if err == nil && stage != nil {
				func() {
					defer workflow.Recover(&sinceErr)
					stage.Lease = leases[strings.ToLower(repo.String())]
					stage.Since, sinceErr = w.sinceCut(ctx, gh, repo, info.StageOid, info.PRs, stage.Lease, now)
				}()
			}
			stagesMu.Lock()
			stages[repo] = stageRead{stage, err, sinceErr}
			stagesMu.Unlock()
		}()
	}
	sg.Wait()
	for _, repo := range names {
		info, ok := data[repo]
		if !ok {
			info = ghapi.ReleaseRepo{Err: fmt.Errorf("no data")}
		}
		if info.Err != nil {
			if lg, ok := w.last[repo]; ok {
				st.Releases = append(st.Releases, clonePRs(lg.rows)...)
				if lg.stage != nil {
					st.Stages = append(st.Stages, staleStage(lg.stage))
				}
				st.Repos = append(st.Repos, repo)
				warns = append(warns, fmt.Sprintf("%s: %s (showing %s's data)", repo.Name, info.Err, lg.at))
			} else {
				warns = append(warns, fmt.Sprintf("%s: %s", repo.Name, info.Err))
			}
			continue
		}
		if info.Archived {
			continue
		}
		if info.Unlisted > 0 {
			warns = append(warns, fmt.Sprintf("%s: %d more open PRs into %s than one read lists (the oldest-updated are not shown)", repo.Name, info.Unlisted, w.cfg.ProductionBranch))
		}
		var rows []*model.PR
		for _, pr := range info.PRs {
			if pr.State == "MERGED" && !MergedRecently(pr, now, w.keep()) {
				continue
			}
			if pr.State != "" && pr.State != "OPEN" && pr.State != "MERGED" {
				continue
			}
			if pr.Repo.IsZero() {
				pr.Repo = repo
			}
			rows = append(rows, pr)
		}
		warns = append(warns, partialWarnings(repo, rows, info.Unreadable, w.cfg.ProductionBranch)...)
		stage, err := stages[repo].stage, stages[repo].err
		if err != nil {
			if lg, ok := w.last[repo]; ok {
				stage = staleStage(lg.stage)
			}
			warns = append(warns, fmt.Sprintf("%s stage: %s", repo.Name, err))
		} else if serr := stages[repo].sinceErr; serr != nil {
			// the row stands without its tail
			warns = append(warns, fmt.Sprintf("%s since the cut: %s", repo.Name, serr))
			err = serr
		}
		if limited == nil {
			limited = rateLimit(err)
		}
		st.Releases = append(st.Releases, rows...)
		if stage != nil {
			st.Stages = append(st.Stages, stage)
		}
		st.Repos = append(st.Repos, repo)
		if err == nil {
			// a stage row kept from before is not this refresh's: the
			// last good read stands, with its own time
			w.last[repo] = lastGood{rows: rows, stage: stage, at: now.Local().Format("15:04")}
		}
	}
	st.index()
	w.annotate(st)
	// the merged releases' deploys side by side, told in row order
	type depRead struct {
		dep  deploys.State
		err  error
		read bool
	}
	deps := make([]depRead, len(st.Releases))
	var dg sync.WaitGroup
	for i, pr := range st.Releases {
		if pr.State != "MERGED" || MergeSHA(pr) == "" || limited != nil {
			continue // past a rate limit: the cached deploy states below
		}
		dg.Add(1)
		go func() {
			defer dg.Done()
			r := depRead{read: true}
			defer func() { deps[i] = r }()
			defer workflow.Recover(&r.err)
			r.dep, r.err = w.deploy.Fetch(ctx, gh, pr.Repo, MergeSHA(pr), false, now)
		}()
	}
	dg.Wait()
	// the cache keeps the merged releases in view, no more
	inView := map[string]bool{}
	for _, pr := range st.Releases {
		if pr.State == "MERGED" && MergeSHA(pr) != "" {
			inView[deploys.Key(pr.Repo, MergeSHA(pr))] = true
		}
	}
	w.deploy.Prune(inView)
	kept, unread := 0, 0 // deploys past a rate limit: shown from their last read, or not at all
	for i, pr := range st.Releases {
		if pr.State != "MERGED" || MergeSHA(pr) == "" {
			continue
		}
		dep, err := deps[i].dep, deps[i].err
		if !deps[i].read {
			err = limited // not read: the limit came first
		}
		if err != nil {
			if ghapi.IsRateLimit(err) {
				limited = cmp.Or(limited, err)
				if last, ok := w.deploy.Last(pr.Repo, MergeSHA(pr)); ok {
					pr.Set(ExtDeploy, last) // the last read, until the limit lifts
					kept++
				} else {
					unread++
				}
				continue // the one warning below says so
			}
			warns = append(warns, fmt.Sprintf("%s#%d deploys: %s", pr.Repo.Name, pr.Number, err))
			continue
		}
		pr.Set(ExtDeploy, dep)
	}
	if limited != nil {
		if kept+unread > 0 {
			var parts []string
			if kept > 0 {
				parts = append(parts, fmt.Sprintf("%d show their last read", kept))
			}
			if unread > 0 {
				parts = append(parts, fmt.Sprintf("%d not read", unread))
			}
			warns = append(warns, fmt.Sprintf("release deploys: %s (%s)", limited, strings.Join(parts, ", ")))
		}
		st.Warnings = warns
		return st, warns, limited
	}
	warns = append(warns, w.noteTracks(ctx, gh, st, now)...)
	st.Warnings = warns
	return st, warns, nil
}

// keepLast is a refresh that stopped at err before any repo was read:
// every repo's last good rows (rather than a blank section), and a
// warning that says so. Only a rate limit is returned (to back off).
func (w *Workflow) keepLast(st *State, warns []string, what string, err error) (workflow.State, []string, error) {
	repos := make([]model.Repo, 0, len(w.last))
	for r := range w.last {
		repos = append(repos, r)
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Name < repos[j].Name })
	for _, r := range repos {
		lg := w.last[r]
		st.Releases = append(st.Releases, clonePRs(lg.rows)...)
		if lg.stage != nil {
			st.Stages = append(st.Stages, lg.stage)
		}
		st.Repos = append(st.Repos, r)
	}
	suffix := ""
	if len(w.last) > 0 {
		suffix = " (showing the last good data)"
	}
	warns = append(warns, what+": "+err.Error()+suffix)
	st.Warnings = warns
	st.index()
	w.annotate(st)
	return st, warns, rateLimit(err)
}

// stageWorkers bounds the repos whose stage row (a compare and two tag
// reads, side by side) is read at once.
const stageWorkers = 4

// rateLimit is err when it is a rate limit, else nil: the one error a
// Refresh returns rather than turns into a warning.
func rateLimit(err error) error {
	if ghapi.IsRateLimit(err) {
		return err
	}
	return nil
}

// clonePRs copies the last-good rows before they are re-annotated. The
// originals may be on screen: the UI goroutine reads their Ext maps
// while this goroutine would write them, and a Go map must not be
// written while it is read.
func clonePRs(in []*model.PR) []*model.PR {
	out := make([]*model.PR, len(in))
	for i, p := range in {
		c := *p
		c.Ext = maps.Clone(p.Ext)
		out[i] = &c
	}
	return out
}

func (w *Workflow) keep() time.Duration {
	if w.cfg.MergedKeepSecs <= 0 {
		return 12 * time.Hour
	}
	return time.Duration(w.cfg.MergedKeepSecs) * time.Second
}

// annotate writes the per-PR info the renderers and actions read. CI
// comes from the rollup here when the token can see it; the core fills
// ExtCI through the Actions fallback for the rest (State.CIPRs).
func (w *Workflow) annotate(st *State) {
	for _, pr := range st.Releases {
		kind := w.Kind(pr)
		old, _ := pr.Get(ExtRel).(*Info)
		info := &Info{Kind: kind, Repo: pr.Repo.Name}
		if old != nil {
			info.MergedSHA = old.MergedSHA
		}
		pr.Set(ExtRel, info)
		if kind == KindHotfix || kind == KindRelease {
			pr.Set(ExtIcon, kind)
		}
		if c, ok := model.ClusterCI(pr); ok {
			pr.Set(ExtCI, c)
		}
	}
}

// Annotate is a no-op: Refresh annotates the state it builds (the
// core's PRs are not releases), and a second pass would only redo it.
func (w *Workflow) Annotate(_ []*model.PR, _ []*model.Issue, _ workflow.State) {}

// Apply stores the state. A nil state (a refresh that stopped at a rate
// limit before this workflow ran) keeps the last one: blanking it would
// drop the releases section and leave a with nothing to tell a release
// by until the next clean refresh.
func (w *Workflow) Apply(app workflow.App, s workflow.State) {
	st, _ := s.(*State)
	if st == nil {
		if old := w.Current(); old != nil {
			app.SetState(Name, old)
		}
		return
	}
	w.mu.Lock()
	w.cur, w.me = st, app.Me()
	w.mu.Unlock()
	app.SetState(Name, st)
}

// AfterApply says so when a merged release's next environment starts
// waiting for me (once per environment) and rebuilds an open release's
// card. A deploy that moves on its own is followed by the poll
// (deployfollow.go), never by pulling whole refreshes in.
func (w *Workflow) AfterApply(app workflow.App) {
	st := w.stateOf(app)
	if st == nil {
		return
	}
	w.announceDeploys(app, st)
	w.noteFollow(st)
	w.noteItems(app, st)
	for _, pr := range st.Releases {
		w.announce(app, pr)
	}
	if pr, ok := app.Detail().(*model.PR); ok && pr != nil && w.isRelease(pr, app.DetailListed(), st) {
		app.BumpDetail()
	}
}

func (w *Workflow) refreshEvery() time.Duration {
	return deploys.RefreshInterval(w.cfg.DeployRefreshSecs)
}

// stateOf is the applied state as the app holds it.
func (w *Workflow) stateOf(app workflow.App) *State {
	if st, ok := app.State(Name).(*State); ok {
		return st
	}
	return nil
}

// ---- helpers shared by the hooks ----

// Kind classifies a PR by its head branch: release, hotfix or other.
func (w *Workflow) Kind(pr *model.PR) string {
	return KindOf(pr.HeadRefName, w.cfg.ReleasePrefix, w.cfg.HotfixPrefix)
}

// KindOf classifies a head branch name by the configured prefixes.
func KindOf(head, releasePrefix, hotfixPrefix string) string {
	if hotfixPrefix != "" && strings.HasPrefix(head, hotfixPrefix) {
		return KindHotfix
	}
	if releasePrefix != "" && strings.HasPrefix(head, releasePrefix) {
		return KindRelease
	}
	return KindOther
}

// InfoOf is the release info on a PR, or nil.
func InfoOf(pr *model.PR) *Info {
	if pr == nil {
		return nil
	}
	i, _ := pr.Get(ExtRel).(*Info)
	return i
}

// infoFor is the release info of a detail PR: its own, its listed row's,
// or the state's row with its identity.
func (w *Workflow) infoFor(pr, listed *model.PR, st *State) *Info {
	if i := InfoOf(pr); i != nil {
		return i
	}
	if i := InfoOf(listed); i != nil {
		return i
	}
	if st != nil && pr != nil {
		return InfoOf(st.Find(pr.Ident()))
	}
	return nil
}

func (w *Workflow) isRelease(pr, listed *model.PR, st *State) bool {
	return w.infoFor(pr, listed, st) != nil
}

// Release is how sure classify is that a PR is a release PR.
type Release int

const (
	// NotRelease: no release info, and the repo or the branches say it
	// is not one.
	NotRelease Release = iota
	// IsRelease: a release (or hotfix, or other PR into production) of an
	// enrolled repo; Info is set.
	IsRelease
	// MaybeRelease: shaped like one (a release or hotfix head into the
	// production branch) but the enrolled repos are not known yet, so
	// nothing should be posted on it until a refresh says.
	MaybeRelease
)

// classify is the release info of pr from wherever it can be had: its
// own, its listed row's, the state's row, or, when none carries it (a PR
// opened by goto, a state that has not loaded or was dropped), its repo
// and branches: open into the production branch of an enrolled repo from
// a release or hotfix head.
func (w *Workflow) classify(pr, listed *model.PR, st *State) (*Info, Release) {
	if i := w.infoFor(pr, listed, st); i != nil {
		return i, IsRelease
	}
	if pr == nil || !w.shaped(pr) {
		return nil, NotRelease
	}
	enrolled, known := w.enrolledRepo(pr.Repo)
	switch {
	case !known:
		return nil, MaybeRelease
	case !enrolled:
		return nil, NotRelease
	}
	return &Info{Kind: w.Kind(pr), Repo: pr.Repo.Name}, IsRelease
}

// shaped reports a PR whose branches make it a release candidate: a
// release or hotfix head into the production branch. A PR with no base
// name (a bare row) is judged by its head alone.
func (w *Workflow) shaped(pr *model.PR) bool {
	if pr.BaseRefName != "" && pr.BaseRefName != w.cfg.ProductionBranch {
		return false
	}
	return w.Kind(pr) != KindOther
}

// ReleaseShaped reports a PR another workflow should leave to this one:
// a release or hotfix head into the production branch of a repo that is,
// or may be, enrolled. The plan workflow asks, so a release PR whose
// thread happens to quote a plan digest is still a release.
func (w *Workflow) ReleaseShaped(pr *model.PR) bool {
	if pr == nil || InfoOf(pr) != nil {
		return pr != nil
	}
	if !w.shaped(pr) {
		return false
	}
	enrolled, known := w.enrolledRepo(pr.Repo)
	return enrolled || !known
}

// enrolledRepo reports whether repo is one this workflow reads, and
// whether that is known: the config's list, else the last refresh's
// discovery, else the discovery cache on disk however old.
func (w *Workflow) enrolledRepo(repo model.Repo) (enrolled, known bool) {
	if !w.cfg.Auto {
		return containsRepo(w.cfg.Repos, repo), true
	}
	w.mu.Lock()
	names := w.enrolled
	w.mu.Unlock()
	if names == nil {
		if cached, ok := LoadCache(w.cfg.Cache, w.org, time.Duration(1<<62), clock.Now()); ok {
			names = cached
		}
	}
	if names == nil {
		return false, false
	}
	return containsRepo(names, repo), true
}

// ExtraRepos is the enrolled release repos as the last refresh read
// them (the config's list before then), so goto reaches a release in a
// repo that is not a review repo.
func (w *Workflow) ExtraRepos() []model.Repo {
	if !w.cfg.Auto {
		return append([]model.Repo(nil), w.cfg.Repos...)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]model.Repo(nil), w.enrolled...)
}

func containsRepo(repos []model.Repo, r model.Repo) bool {
	for _, x := range repos {
		if strings.EqualFold(x.Owner, r.Owner) && strings.EqualFold(x.Name, r.Name) {
			return true
		}
	}
	return false
}

// NotARelease reports an open PR into production from a branch that is
// neither release/* nor hotfix/*: only release cuts and hotfixes ship to
// production, so a, M and D refuse it. A row with no head branch name is
// not judged.
func (w *Workflow) NotARelease(pr *model.PR) bool {
	kind := ""
	if i := InfoOf(pr); i != nil {
		kind = i.Kind
	}
	if kind == "" && pr.HeadRefName != "" {
		kind = w.Kind(pr)
	}
	return kind == KindOther
}

// NotAReleaseWhy explains the refusal.
func (w *Workflow) NotAReleaseWhy(pr *model.PR) string {
	head := pr.HeadRefName
	if head == "" {
		head = "its branch"
	}
	return fmt.Sprintf("not a release: %s is neither %s* nor %s*; only release cuts and hotfixes ship to %s",
		head, w.cfg.ReleasePrefix, w.cfg.HotfixPrefix, w.cfg.ProductionBranch)
}

// MergedRecently reports a MERGED PR merged within keep.
func MergedRecently(pr *model.PR, now time.Time, keep time.Duration) bool {
	if pr.State != "MERGED" || pr.MergedAt == nil || pr.MergedAt.IsZero() {
		return false
	}
	return now.Sub(*pr.MergedAt) <= keep
}

// MergeSHA is the merge commit of a merged release: GraphQL's
// mergeCommit, or the sha M got back this session.
func MergeSHA(pr *model.PR) string {
	if pr.MergeCommit != nil && pr.MergeCommit.Oid != "" {
		return pr.MergeCommit.Oid
	}
	if i := InfoOf(pr); i != nil {
		return i.MergedSHA
	}
	return ""
}

// Label is the chip on a release row. reviewDecision is null on a repo
// whose ruleset asks 0 approvals, so the opinionated reviews are the
// fallback.
func (w *Workflow) Label(pr *model.PR, me string, localApproved bool) string {
	if w.NotARelease(pr) && pr.State != "MERGED" {
		return LabelOther
	}
	if pr.IsDraft {
		return model.LabelDraft
	}
	if pr.State == "MERGED" {
		return model.LabelMerged
	}
	if localApproved {
		return model.LabelApprovedMe
	}
	if pr.MyApprovalStands(me) {
		return model.LabelApprovedMe
	}
	if pr.ReviewDecision == "CHANGES_REQUESTED" {
		return model.LabelChanges
	}
	// my approval of an older head no longer counts: it needs mine again
	if s := model.StuckOf(pr, nil, me); s.Kind == model.StuckStale && s.Mine {
		return LabelNeeds
	}
	// an approval of the head first; one of an older commit says so
	stale := ""
	for _, r := range pr.Opinions.Nodes {
		if r.State != "APPROVED" {
			continue
		}
		who := r.Author.Login
		if who == "" {
			who = "?"
		}
		if !model.ShaMoved(r.CommitOid(), pr.HeadRefOid) {
			return "approved by " + who
		}
		if stale == "" {
			stale = "approved by " + who + " · stale"
		}
	}
	if stale != "" {
		return stale
	}
	if pr.ReviewDecision == "APPROVED" {
		return model.LabelApproved
	}
	return LabelNeeds
}

// LabelStyle is the chip style of a label.
func LabelStyle(label string) string {
	switch label {
	case LabelNeeds:
		return "chip.await"
	case LabelOther:
		return "chip.state"
	}
	if s, ok := model.ChipForLabel[label]; ok {
		return s
	}
	return "chip.approved"
}

// InReleaseWindow reports whether an approved release may be merged at
// its slot right now: from the window's release_from to its end, in its
// zone. Without a window workflow there is no slot: always true.
func (w *Workflow) InReleaseWindow(now time.Time) bool {
	if w.win == nil {
		return true
	}
	return w.win.Local().InSpan(now, w.win.ReleaseFrom, w.win.End)
}

// nightPhraser is what the window workflow may implement to name the
// night a plain approval queues for ("tonight's", "tomorrow night's").
type nightPhraser interface {
	QueueNightPhrase(now time.Time) string
}

// NightPhrase is whose window an approval queues for right now:
// "tonight's 23:00 ET" until the cutoff, "tomorrow night's 23:00 ET"
// after it; "the maintenance" when there is no window config.
func (w *Workflow) NightPhrase(now time.Time) string {
	if w.win == nil {
		return "the maintenance"
	}
	loc := w.win.Local()
	when := loc.T(w.win.Start)
	if np, ok := w.window.(nightPhraser); ok {
		if s := np.QueueNightPhrase(now); s != "" {
			return s + " " + when
		}
	}
	lt := loc.In(now)
	cur := clock.HM{H: lt.Hour(), M: lt.Minute()}
	if cur.Minutes() >= w.win.Cutoff.Minutes() {
		return "tomorrow night's " + when
	}
	return "tonight's " + when
}

// where is "repo#N": a release lives in another repo than the reviews.
func where(pr *model.PR) string { return model.Ref(pr.Repo, pr.Number, true) }

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// partialWarnings says what GitHub answered for in part: each listed PR
// that stands on its plain fields (no checks, reviews or merge state on
// the row until a refresh reads it whole), and each it would not answer
// for at all.
func partialWarnings(repo model.Repo, rows []*model.PR, unread []ghapi.Unread, prod string) []string {
	var out []string
	for _, pr := range rows {
		if pr.ReadInPart != "" {
			out = append(out, fmt.Sprintf("%s: GitHub read #%d in part (%s): it lists without its checks, reviews or merge state; check those on GitHub", repo.Name, pr.Number, pr.ReadInPart))
		}
	}
	var nums []string
	var whys []string
	seen := map[string]bool{}
	for _, u := range unread {
		if u.Number > 0 {
			nums = append(nums, fmt.Sprintf("#%d", u.Number))
		}
		if !seen[u.Why] {
			seen[u.Why] = true
			whys = append(whys, u.Why)
		}
	}
	if n := len(unread); n > 0 {
		what := fmt.Sprintf("%d %s", n, plural(n, "PR", "PRs"))
		if len(nums) == n {
			what = strings.Join(nums, ", ")
		}
		out = append(out, fmt.Sprintf("%s: GitHub would not read %s into %s (%s): not listed", repo.Name, what, prod, strings.Join(whys, "; ")))
	}
	return out
}
