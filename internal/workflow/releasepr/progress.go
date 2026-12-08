package releasepr

// A release in flight is followed from the moment it is sent on its way
// (a /release-now command, or the window's slot) to its outcome. The
// signals are spread over two repos: the release repo carries the PR
// (its labels, the outcome comment the release job leaves, the merge),
// the manifest repo carries the run that does the work (apply.yml's
// "app release" job, whose steps say where it stands) and, on a window
// night, the manifest issue with the item's status. The tracker keeps
// one record per release on the workflow, under its own lock: the
// refresh goroutine and the poll goroutine hand it new values, the UI
// goroutine swaps them in, and derive turns the pile into one phase.

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/keymap"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// The phases of a release in flight, in the order they happen; the
// terminal ones end the tracking (a newer run reopens it).
const (
	PhaseScheduled   = "scheduled"        // window:scheduled, the slot ahead
	PhaseWaitingSlot = "waiting for slot" // the manifest item waits (terraform items, /release), or the slot passed with no run
	PhaseDispatched  = "dispatched"       // the command is posted (or the manifest says dispatched), no run seen yet
	PhaseNotTold     = "not told"         // this session posted the command but its dispatch to the manifest repo failed: nothing will pick it up (M merges it by hand)
	PhaseLaneQueued  = "queued in lane"   // server_lane: the manifest repo took the command and releases it after the ones ahead (the lane's queued label)
	PhaseSetup       = "setup"            // the run's steps before the validation
	PhaseValidating  = "validating"
	PhaseMerging     = "merging"
	PhaseApproving   = "approving envs"
	PhaseDeploying   = "deploying"
	PhaseVerifying   = "verifying"
	PhaseFinishing   = "finishing"

	PhaseReleased     = "released"
	PhasePending      = "deploy waiting" // merged; the deploy waits: on an environment approval, for its run to start, or for its run to end (window:pending); a later outcome comment settles it
	PhaseReverted     = "reverted"       // merged, failed verification and was reverted at the runtime; the production branch still holds the merge
	PhaseFailed       = "failed"
	PhaseRefused      = "refused"
	PhaseUnverifiable = "unverifiable"
	PhaseNotRun       = "not run"
	PhaseRolled       = "rolled"
	PhaseBumped       = "bumped"   // the freeze left it out of tonight (the manifest flag); its approval stands
	PhaseCanceled     = "canceled" // the run, or the manifest item, was canceled: nothing merged
	PhaseLost         = "lost track"
	PhaseBypassed     = "merged, not released" // merged after the release job refused it: no release job ran or verified it
	PhaseHeld         = "held"                 // server_lane: a release ahead of it in the lane did not verify; its approval stands, A releases it again
)

// runPhases is the order of the phases a run walks through: the rail's
// segments.
var runPhases = []string{PhaseSetup, PhaseValidating, PhaseMerging, PhaseApproving, PhaseDeploying, PhaseVerifying, PhaseFinishing}

// terminalPhases end the tracking.
var terminalPhases = map[string]bool{
	PhaseReleased: true, PhasePending: true, PhaseFailed: true, PhaseRefused: true, PhaseUnverifiable: true,
	PhaseNotRun: true, PhaseRolled: true, PhaseBumped: true, PhaseCanceled: true, PhaseLost: true,
	PhaseHeld: true, PhaseBypassed: true, PhaseReverted: true,
}

// Terminal reports a phase that ends the tracking.
func Terminal(phase string) bool { return terminalPhases[phase] }

// PhaseIndex is a run phase's place on the rail (0..len-1), -1 for the
// phases before the run and the terminal ones.
func PhaseIndex(phase string) int {
	for i, p := range runPhases {
		if p == phase {
			return i
		}
	}
	return -1
}

// stepPhases maps a step's name, by prefix, to the phase it belongs to.
// Anything unmatched belongs to the phase of the step before it (setup
// before the first named step). The names are the release job's, as its
// workflow file writes them; the match is a prefix so a wording tweak
// after the first words does not lose the phase.
var stepPhases = []struct{ prefix, phase string }{
	{"re-validate", PhaseValidating},
	{"validate", PhaseValidating},
	{"merge the release pr", PhaseMerging},
	{"merge", PhaseMerging},
	{"approve the environment", PhaseApproving},
	{"wait for the deploy", PhaseDeploying},
	{"verify", PhaseVerifying},
	{"outcome", PhaseFinishing},
	{"write the apply-log", PhaseFinishing},
	{"fail the run unless", PhaseFinishing},
}

// stepPhaseAfter is the phase of a step that follows a step in phase
// prev: the phase its name names, else prev. A step no prefix names
// (a token, a role, a gate) is part of what runs around it, so one
// between verify and the outcome never sends the rail back to setup,
// and a failure there is not "at setup".
func stepPhaseAfter(name, prev string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, sp := range stepPhases {
		if strings.HasPrefix(n, sp.prefix) {
			return sp.phase
		}
	}
	return prev
}

// Step is one step of the release job, with its phase.
type Step struct {
	Name, Phase, Status, Conclusion string
	StartedAt, CompletedAt          time.Time
}

// Progress is where a release stands: what the renderers read.
type Progress struct {
	Phase    string
	Terminal bool
	Since    time.Time // when the current phase began (the chip's elapsed)
	Started  time.Time // when the release was sent on its way (the T+ clock)
	Detail   string    // the step name, the manifest status, the outcome detail, the refusal reason
	SlotAt   time.Time // the window slot, when known
	// SlotEstimate: SlotAt is an estimate (the manifest's
	// start_is_estimate), not a fixed slot; Ahead is the item ahead in
	// its lane that is not done yet, when known.
	SlotEstimate bool
	Ahead        string
	// SettleSecs and BudgetSecs are the manifest item's settle and whole
	// estimate (0: the defaults, settleSecs and apply_budget_mins).
	SettleSecs, BudgetSecs int
	// VerifyingAt is when the release job said the deploy succeeded and
	// verification began (its "Deployed — verifying" comment): the
	// settle meter counts from it.
	VerifyingAt time.Time

	RunID      int64
	RunAttempt int
	RunURL     string
	Steps      []Step

	Outcome   string // verified | refused | apply_failed | deploy_pending | deploy_failed | unverifiable | revert_failed | not_run
	FailPhase string // the run phase a failed run died in, when known
	MergeSHA  string
	Approver  string // from the outcome comment, when it says
	Night     string // the window night, when on one
	// PendingWhy is what a deploy-waiting release waits for:
	// PendingNoRun, PendingRunning, or PendingEnv.
	PendingWhy string
	// LaneResumes: held by a crash of the release lane, which resumes it
	// on its own (its command stands): no second command is wanted.
	LaneResumes bool

	DeployDone, DeployTotal int // the app repo's runs on the merge, from the deploy state

	Source string // comment | label | run | manifest | command | deploy
	// Ignored names an outcome comment that was not the release job's
	// (no bot author, or no Run: line naming a run of the manifest
	// repo): it is shown, never believed
	Ignored   string
	PollErr   string // the last poll's failure and what happens next, shown in the card
	UpdatedAt time.Time
}

// OutcomeOnly reports an ending known only from a label or a comment,
// with no run of the release job behind it: the rail shows the outcome,
// not phases nobody saw happen.
func (p Progress) OutcomeOnly() bool {
	return p.Terminal && p.RunID == 0 && p.RunURL == "" && len(p.Steps) == 0 && (p.Source == "label" || p.Source == "comment")
}

// Moving reports a release whose clock runs and whose chip spins: in
// flight, and not stalled on a dispatch that never reached the
// manifest repo.
func (p Progress) Moving(now time.Time) bool {
	return liveProgress(p, now) && p.Phase != PhaseNotTold
}

// Elapsed is how long the current phase has run at now.
func (p Progress) Elapsed(now time.Time) time.Duration {
	if p.Since.IsZero() {
		return 0
	}
	return now.Sub(p.Since)
}

// track is one followed release; w.mu guards every field. Values that
// goroutines produce (comments, run, job, item) are replaced whole and
// never mutated in place.
type track struct {
	repo   model.Repo
	number int

	firstSeen    time.Time // when the tracker noticed it
	nowPostedAt  time.Time // this session posted the command then
	nowCommentID int64     // and the comment's id (or the one a re-fired dispatch named)
	commentsAt   time.Time // pr.UpdatedAt when comments were last read
	comments     []model.Comment

	run      *model.WorkflowRun
	job      *model.WorkflowJob
	runDone  bool // the final jobs read after completion is in
	infraOff bool // the manifest repo's runs are unreadable this session
	item     *workflow.ManifestItem
	pollErr  string
	notTold  bool // this session posted the command but the dispatch to the manifest repo failed

	cur        Progress
	shownPhase string // the phase the row last drew: a change starts its effects
	sawLive    bool   // in flight at some point this session: its outcome is news
	// laneLeft is when a release that waited in the release lane (queued
	// in lane) left it: its run started then, so its countdown and its
	// timeout count from there, not from the command
	laneLeft time.Time
}

// set swaps in a fresh derive. A release seen in flight this session
// earns an announcement when it ends; one already finished when the
// tracker first saw it does not.
func (t *track) set(p Progress) {
	if t.cur.Phase == PhaseLaneQueued && p.Phase != PhaseLaneQueued && !p.Started.IsZero() {
		t.laneLeft = p.Started
	}
	t.cur = p
	if p.Phase != "" && !p.Terminal {
		t.sawLive = true
	}
}

// show starts the row's effects when the phase moved since it was last
// drawn; the first phase drawn starts none.
func (t *track) show(f *fx.Fx, pr *model.PR) {
	if t.cur.Phase != t.shownPhase {
		if t.shownPhase != "" {
			notePhaseChange(f, pr, t.shownPhase, t.cur.Phase)
		}
		t.shownPhase = t.cur.Phase
	}
}

// pollPatch is what one poll cycle learned about one release.
type pollPatch struct {
	run      *model.WorkflowRun // nil: unchanged
	job      *model.WorkflowJob
	comments []model.Comment // nil: not read
	infraOff bool
	err      string
	deploy   *deploys.State // a followed deploy read again (deployfollow.go); nil: not read
}

// progressOf is the release's progress for the renderers.
func (w *Workflow) progressOf(pr *model.PR) (Progress, bool) {
	if pr == nil {
		return Progress{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.progress[pr.Ident()]
	if !ok || t.cur.Phase == "" {
		return Progress{}, false
	}
	return t.cur, true
}

// trackFor returns the release's record, making one when make is set.
func (w *Workflow) trackFor(pr *model.PR, mk bool, now time.Time) *track {
	id := pr.Ident()
	t, ok := w.progress[id]
	if !ok && mk {
		t = &track{repo: pr.Repo, number: pr.Number, firstSeen: now}
		w.progress[id] = t
	}
	return t
}

// notePosted records that this session posted the release-now command
// on the PR just now: the release is in flight from here. told is false
// when the dispatch to the manifest repo failed, so the card says
// nothing will pick it up on its own.
func (w *Workflow) notePosted(pr *model.PR, now time.Time, told bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.trackFor(pr, true, now)
	t.nowPostedAt, t.notTold = now, !told
	t.set(w.derive(pr, t, now))
}

// noteComment records the id of the command comment this session
// posted, for a dispatch fired again later.
func (w *Workflow) noteComment(pr *model.PR, now time.Time, id int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.trackFor(pr, true, now).nowCommentID = id
}

// laneRelabelLag is how long after this session posts a command a held
// release's held label may still show: the manifest repo validates the
// command, then swaps held for queued.
const laneRelabelLag = 3 * time.Minute

// unpickedAfter is how long a posted command may wait for its run
// before M may merge the release by hand: the run usually shows within
// a minute of the dispatch.
const unpickedAfter = 5 * time.Minute

// dispatchFailed reports a release whose command is posted but that no
// run has picked up: this session's dispatch to the manifest repo
// failed, or the command has sat on the PR for unpickedAfter with no run
// (posted by hand without the dispatch, or by a session that has since
// restarted and forgotten its failure). Only then does M merge it by
// hand outside the window.
func (w *Workflow) dispatchFailed(pr *model.PR) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	t, ok := w.progress[pr.Ident()]
	if !ok {
		return false
	}
	if w.cfg.ServerLane {
		// the lane may hold an accepted command for a long while: M merges
		// out of its order only when the dispatch surely failed
		return t.notTold
	}
	return t.notTold || (t.cur.Phase == PhaseDispatched && !t.cur.Since.IsZero() && clock.Now().Sub(t.cur.Since) >= unpickedAfter)
}

// ---- refresh goroutine ----

// noteTracks (worker goroutine) decides which releases of the fresh
// state are followed and reads their comments once per update: an open
// release with an approving review may carry the command, a release
// merged within the last half hour may carry the outcome, a scheduled
// one is on a manifest. Releases that left the state are forgotten.
// Reading comments is the one call here; it fails soft.
func (w *Workflow) noteTracks(ctx context.Context, gh ghapi.Client, st *State, now time.Time) []string {
	var warns []string
	keep := map[model.Ident]bool{}
	for _, pr := range st.Releases {
		cand := w.candidate(pr, now)
		w.mu.Lock()
		t := w.trackFor(pr, cand, now)
		var stale, inRun bool
		if t != nil {
			stale = t.commentsAt.IsZero() || pr.UpdatedAt.After(t.commentsAt)
			inRun = t.run != nil && !t.runDone
		}
		w.mu.Unlock()
		if t == nil {
			continue
		}
		keep[pr.Ident()] = true
		// a run in progress owns the story; the comment lands at its end
		if stale && !inRun {
			cs, err := gh.PRComments(ctx, pr.Repo, pr.Number)
			if err != nil {
				warns = append(warns, fmt.Sprintf("%s comments: %s", where(pr), err))
				if ghapi.IsRateLimit(err) {
					return warns
				}
			} else {
				w.mu.Lock()
				t.comments, t.commentsAt = cs, pr.UpdatedAt
				w.mu.Unlock()
			}
		}
		w.mu.Lock()
		t.set(w.derive(pr, t, now)) // Phase "" when nothing is in flight: the record only remembers the comments read
		w.mu.Unlock()
	}
	w.mu.Lock()
	for id := range w.progress {
		if !keep[id] {
			delete(w.progress, id)
		}
	}
	w.mu.Unlock()
	return warns
}

// candidate reports a release worth reading comments for. A release
// whose deploy waits stays one until a later outcome comment settles it,
// whatever its labels and however long ago it merged.
func (w *Workflow) candidate(pr *model.PR, now time.Time) bool {
	if w.win != nil {
		for _, l := range []string{w.win.ScheduledLabel, w.win.AppliedLabel, w.win.FailedLabel, w.win.PendingLabel, w.win.RevertedLabel} {
			if l != "" && pr.Labels.Has(l) {
				return true
			}
		}
	}
	w.mu.Lock()
	t, ok := w.progress[pr.Ident()]
	pending := ok && t.cur.Phase == PhasePending
	w.mu.Unlock()
	if pending {
		return true
	}
	switch pr.State {
	case "OPEN", "":
		return hasApproval(pr)
	case "MERGED":
		return pr.MergedAt != nil && now.Sub(*pr.MergedAt) <= 30*time.Minute
	}
	return false
}

// hasApproval reports an approved release by its decision or any
// approving review, however old: it may carry the command.
func hasApproval(pr *model.PR) bool {
	return pr.ReviewDecision == "APPROVED" || approvedWithin(pr, time.Time{}, 0)
}

// ---- the poll (its own goroutine) ----

// PollEvery is the poll cadence from config: progress_poll_secs while a
// release is in flight, deploy_refresh_secs while only a merged
// release's deploy is followed.
func (w *Workflow) PollEvery() time.Duration {
	if w.cfg.ProgressPollSecs > 0 && w.progressLive(clock.Now()) {
		return time.Duration(w.cfg.ProgressPollSecs) * time.Second
	}
	if w.followsDeploys() {
		return w.refreshEvery()
	}
	if w.cfg.ProgressPollSecs <= 0 {
		return 0
	}
	return time.Duration(w.cfg.ProgressPollSecs) * time.Second
}

// Live reports a release in flight worth polling: anything past
// scheduled that is not terminal, and a scheduled one from ten minutes
// before its slot.
func (w *Workflow) Live(app workflow.App) bool {
	return (w.cfg.ProgressPollSecs > 0 && w.progressLive(app.Now())) || w.followsDeploys()
}

// progressLive reports a release in flight worth polling.
func (w *Workflow) progressLive(now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, t := range w.progress {
		if liveProgress(t.cur, now) {
			return true
		}
	}
	return false
}

func liveProgress(p Progress, now time.Time) bool {
	switch {
	case p.Phase == "" || p.Terminal:
		return false
	case p.Phase == PhaseScheduled:
		lead := 10 * time.Minute
		if p.SlotEstimate {
			// it may start as soon as the item ahead is final: as early
			// as the window's start, an hour or so before the estimate
			lead = estimateLead
		}
		return !p.SlotAt.IsZero() && now.After(p.SlotAt.Add(-lead))
	}
	return true
}

// estimateLead is how long before an estimated start a scheduled
// release is polled: an event-driven lane starts it once the item ahead
// is final, so it can go well before its estimate.
const estimateLead = 90 * time.Minute

// Poll reads what moved: one listing of the manifest repo's apply runs
// when a live release has no run yet (or its run is done and nothing
// says why), the jobs of each run in progress, and the comments of each
// release with no run in progress. It reads a snapshot of the records
// and returns new values; nothing it holds is written here.
func (w *Workflow) Poll(ctx context.Context, gh ghapi.Client) (any, error) {
	now := clock.Now() // no app on this goroutine; app.Now reads the same clock
	type job struct {
		id model.Ident
		t  track // a copy
	}
	var jobs []job
	w.mu.Lock()
	for id, t := range w.progress {
		if w.cfg.ProgressPollSecs > 0 && liveProgress(t.cur, now) {
			jobs = append(jobs, job{id, *t})
		}
	}
	w.mu.Unlock()
	if len(jobs) == 0 {
		patches := map[model.Ident]*pollPatch{}
		if err := w.pollDeploys(ctx, gh, patches); err != nil || len(patches) > 0 {
			return patches, err
		}
		return nil, nil
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].id.String() < jobs[j].id.String() })
	// every live release gets a patch, if only to clear the last cycle's error
	patches := map[model.Ident]*pollPatch{}
	for _, j := range jobs {
		patches[j.id] = &pollPatch{}
	}
	patch := func(id model.Ident) *pollPatch { return patches[id] }
	// (a) the runs listing, once, when someone needs a run
	w.mu.Lock()
	target := w.manifestTarget
	w.mu.Unlock()
	var runs []model.WorkflowRun
	listed := false
	for _, j := range jobs {
		if j.t.infraOff || target.IsZero() || w.cfg.ApplyWorkflow == "" {
			continue
		}
		if j.t.run == nil || (j.t.runDone && !j.t.cur.Terminal) {
			if !listed {
				listed = true
				since := time.Time{}
				for _, k := range jobs {
					if s := k.t.cur.Started; !s.IsZero() && (since.IsZero() || s.Before(since)) {
						since = s
					}
				}
				if !since.IsZero() {
					since = since.Add(-5 * time.Minute)
				}
				var err error
				runs, err = gh.WorkflowFileRuns(ctx, target, w.cfg.ApplyWorkflow, "repository_dispatch", since)
				if err != nil {
					if ghapi.IsRateLimit(err) {
						return patches, err
					}
					for _, k := range jobs {
						p := patch(k.id)
						p.err = "runs: " + err.Error()
						if ghapi.IsPermission(err) {
							p.infraOff = true
						}
					}
					runs = nil
				}
			}
			if r := w.matchRun(runs, j.t); r != nil && (j.t.run == nil || r.ID != j.t.run.ID) {
				rr := *r
				patch(j.id).run = &rr
			}
		}
	}
	// (b) the jobs of each run in progress (the fresh one included)
	for _, j := range jobs {
		run := j.t.run
		if p := patches[j.id]; p.run != nil {
			run = p.run
		}
		if run == nil || j.t.infraOff || (j.t.runDone && patches[j.id].run == nil) {
			continue
		}
		js, err := gh.RunJobs(ctx, target, run.ID)
		if err != nil {
			if ghapi.IsRateLimit(err) {
				return patches, err
			}
			patch(j.id).err = "jobs: " + err.Error()
			continue
		}
		if jb := pickJob(js); jb != nil {
			patch(j.id).job = jb
		}
	}
	// (c) comments while no run is in progress: the outcome lands there
	for _, j := range jobs {
		run := j.t.run
		if p := patches[j.id]; p.run != nil {
			run = p.run
		}
		inProgress := run != nil && run.Status != "completed" && !j.t.runDone
		if inProgress {
			continue
		}
		cs, err := gh.PRComments(ctx, j.t.repo, j.t.number)
		if err != nil {
			if ghapi.IsRateLimit(err) {
				return patches, err
			}
			patch(j.id).err = "comments: " + err.Error()
			continue
		}
		patch(j.id).comments = cs
	}
	return patches, w.pollDeploys(ctx, gh, patches)
}

// matchRun is the newest run whose title names the release, created at
// or after the release was sent on its way (less a few minutes' clock
// skew); nil when none.
func (w *Workflow) matchRun(runs []model.WorkflowRun, t track) *model.WorkflowRun {
	match := w.runMatch(t.repo, t.number)
	if match == "" {
		return nil
	}
	floor := t.cur.Started
	if floor.IsZero() {
		floor = t.firstSeen
	}
	floor = floor.Add(-5 * time.Minute)
	var best *model.WorkflowRun
	for i := range runs {
		r := &runs[i]
		if !titleNames(r.DisplayTitle, match) || r.CreatedAt.Before(floor) {
			continue
		}
		if best == nil || r.CreatedAt.After(best.CreatedAt) {
			best = r
		}
	}
	return best
}

// runMatch renders apply_run_match for the release.
func (w *Workflow) runMatch(repo model.Repo, number int) string {
	m := w.cfg.ApplyRunMatch
	if m == "" {
		return ""
	}
	return strings.NewReplacer("{repo}", repo.Name, "{number}", strconv.Itoa(number)).Replace(m)
}

// titleNames reports the match inside title not followed by another
// digit (rel:web#4 is not rel:web#42).
func titleNames(title, match string) bool {
	for start := 0; ; {
		i := strings.Index(title[start:], match)
		if i < 0 {
			return false
		}
		end := start + i + len(match)
		if end >= len(title) || title[end] < '0' || title[end] > '9' {
			return true
		}
		start = end
	}
}

// pickJob is the release job among a run's jobs: the one named "app
// release", else the first.
func pickJob(jobs []model.WorkflowJob) *model.WorkflowJob {
	if len(jobs) == 0 {
		return nil
	}
	for i := range jobs {
		if strings.HasPrefix(strings.ToLower(jobs[i].Name), "app release") {
			j := jobs[i]
			return &j
		}
	}
	j := jobs[0]
	return &j
}

// ApplyPoll (UI goroutine) folds a poll's patches into the records,
// re-derives each release and announces outcomes.
func (w *Workflow) ApplyPoll(app workflow.App, patch any) {
	patches, ok := patch.(map[model.Ident]*pollPatch)
	if !ok {
		return
	}
	st := w.stateOf(app)
	now := app.Now()
	var changed []*model.PR
	moved := false
	for id, p := range patches {
		if p.deploy == nil || st == nil {
			continue
		}
		if pr := st.Find(id); pr != nil {
			if applyDeploy(pr, *p.deploy) {
				moved = true
			}
			changed = append(changed, pr)
		}
	}
	if moved {
		app.RefreshSoon(deployMovedRefresh)
	}
	if st != nil {
		w.announceDeploys(app, st)
		w.noteFollow(st)
	}
	w.mu.Lock()
	for id, p := range patches {
		t, ok := w.progress[id]
		if !ok {
			continue
		}
		if p.run != nil {
			if t.run == nil || p.run.ID != t.run.ID {
				t.job, t.runDone = nil, false
			}
			t.run = p.run
		}
		if p.job != nil {
			if t.job != nil && p.job.RunAttempt > t.job.RunAttempt {
				t.runDone = false
			}
			t.job = p.job
			if p.job.Status == "completed" {
				t.runDone = true
				if t.run != nil && t.run.Status != "completed" {
					r := *t.run
					r.Status, r.Conclusion = "completed", p.job.Conclusion
					t.run = &r
				}
			}
		}
		if p.comments != nil {
			t.comments = p.comments
		}
		if p.infraOff {
			t.infraOff = true
		}
		t.pollErr = p.err
		var pr *model.PR
		if st != nil {
			pr = st.Find(id)
		}
		if pr == nil {
			continue // not applied yet: the next AfterApply derives it from the real PR
		}
		t.set(w.derive(pr, t, now))
		t.show(app.Fx(), pr)
		changed = append(changed, pr)
	}
	w.mu.Unlock()
	for _, pr := range changed {
		w.announce(app, pr)
	}
	if pr, ok := app.Detail().(*model.PR); ok && pr != nil {
		for _, c := range changed {
			if c.Ident() == pr.Ident() {
				app.BumpDetail()
				break
			}
		}
	}
	w.noteInfraOff(app)
}

// noteInfraOff says once per session that the manifest repo's runs are
// out of reach: the app-repo half still works.
func (w *Workflow) noteInfraOff(app workflow.App) {
	w.mu.Lock()
	off := false
	for _, t := range w.progress {
		if t.infraOff {
			off = true
		}
	}
	said := w.infraOffSaid
	if off {
		w.infraOffSaid = true
	}
	w.mu.Unlock()
	if off && !said {
		app.Notice(fmt.Sprintf("release progress: %s's Actions are not readable with this token — following the PR's labels and comments only", w.manifestRepo(app)))
	}
}

// ---- announcing ----

// announce says how a release ended, once per flight seen this session:
// a re-dispatch that ends the same way is announced again, and an
// outcome that predates the session is not news.
func (w *Workflow) announce(app workflow.App, pr *model.PR) {
	w.mu.Lock()
	t, ok := w.progress[pr.Ident()]
	if !ok || !t.cur.Terminal || !t.sawLive {
		w.mu.Unlock()
		return
	}
	t.sawLive = false
	p := t.cur
	w.mu.Unlock()
	wh := where(pr)
	switch p.Phase {
	case PhaseReleased:
		msg := fmt.Sprintf("%s released", wh)
		if p.MergeSHA != "" {
			msg += " — verified on " + model.ShortSHA(p.MergeSHA)
		}
		if !p.Started.IsZero() && !p.UpdatedAt.IsZero() && p.UpdatedAt.After(p.Started) {
			msg += " after " + deploys.FmtSecs(p.UpdatedAt.Sub(p.Started))
		}
		app.OK(msg + w.laneNote(pr))
		app.Launch()
	case PhasePending:
		if p.PendingWhy == PendingNoRun || p.PendingWhy == PendingRunning {
			what := "no deploy run has started yet"
			if p.PendingWhy == PendingRunning {
				what = "its deploy run is still running"
			}
			app.Notice(fmt.Sprintf("%s merged; %s — followed until a later outcome comment settles it", wh, what))
			break
		}
		msg := fmt.Sprintf("%s merged; its deploy waits on an environment approval", wh)
		if envs := waitingEnvs(pr); envs != "" {
			msg = fmt.Sprintf("%s merged; its deploy waits on %s", wh, envs)
		} else if p.Detail != "" {
			msg += " (" + p.Detail + ")"
		}
		if autoOnly(pr) {
			// automation reviews it and still has its grace: nothing
			// for the viewer to press yet
			app.Notice(msg + ", left to the automation that reviews it")
			break
		}
		app.Next(msg + " — press " + keymap.S(keymap.Deploys) + " on its row")
	case PhaseFailed, PhaseUnverifiable:
		msg := fmt.Sprintf("%s release FAILED", wh)
		if p.Phase == PhaseUnverifiable {
			msg = fmt.Sprintf("%s release UNVERIFIABLE", wh)
		}
		switch {
		case strings.HasPrefix(p.Detail, "at "): // the step it died at reads on
			msg += " " + p.Detail
		case p.Detail != "":
			msg += " — " + p.Detail
		}
		if p.RunURL != "" {
			msg += "; run: " + p.RunURL
		}
		app.Fail(msg)
	case PhaseBypassed:
		app.Fail(fmt.Sprintf("%s was merged outside the release job — %s", wh, p.Detail))
	case PhaseReverted:
		app.Fail(fmt.Sprintf("%s release FAILED VERIFICATION and was %s", wh, w.revertedNext()))
	case PhaseRefused:
		msg := fmt.Sprintf("%s release refused", wh)
		if p.Detail != "" {
			msg += " — " + p.Detail
		}
		app.Fail(msg)
	case PhaseLost:
		app.Notice(fmt.Sprintf("lost track of %s's release after %s — check the manifest repo's Actions", wh, deploys.FmtSecs(w.progressTimeout())))
	default: // rolled, not run, canceled
		msg := fmt.Sprintf("%s release %s", wh, p.Phase)
		if p.Detail != "" {
			msg += " — " + p.Detail
		}
		app.Notice(msg)
	}
}

// waitingEnvs names the environments a merged release's deploy waits on
// ("stg", "stg and prod"), or "".
func waitingEnvs(pr *model.PR) string {
	dep, ok := pr.Get(ExtDeploy).(deploys.State)
	if !ok {
		return ""
	}
	var envs []string
	for _, wt := range dep.Waits {
		envs = append(envs, wt.EnvName)
	}
	return strings.Join(envs, " and ")
}

// autoOnly: the merged release's deploy waits, and every wait is one
// automation approves that is not yet put to the viewer.
func autoOnly(pr *model.PR) bool {
	dep, ok := pr.Get(ExtDeploy).(deploys.State)
	return ok && dep.AllLeft()
}

func (w *Workflow) progressTimeout() time.Duration {
	if w.cfg.ProgressTimeoutSecs <= 0 {
		return 90 * time.Minute
	}
	return time.Duration(w.cfg.ProgressTimeoutSecs) * time.Second
}

// What a deploy-waiting release waits for (Progress.PendingWhy).
const (
	PendingEnv     = "env"     // a required-reviewer environment approval
	PendingNoRun   = "no-run"  // no deploy run has started yet
	PendingRunning = "running" // the deploy run is still running
)

// RevertedNext is a reverted release's next step; {branch} is the
// production branch.
const RevertedNext = "reverted at the runtime — an approver merges a revert PR into {branch}; until then a push to {branch} redeploys this release"

// ---- derivation ----

// Comment grammar: the outcome comment the release job leaves, and the
// refusal the dispatcher posts when the command is not accepted.
var (
	outcomeHeadRE = regexp.MustCompile(`(?m)^## (Released|Release NOT RUN|Release FAILED: merge refused|Release merged; the deploy is WAITING on an environment approval|Release merged; the deploy is WAITING: no deploy run has started yet|Release merged; the deploy is WAITING: the deploy run is still running|Release FAILED: the deploy did not succeed|Release UNVERIFIABLE|Release FAILED VERIFICATION, NOT reverted|Release FAILED VERIFICATION and was REVERTED at the runtime)(?: ?\(|\s*$)`)
	outcomeLineRE = regexp.MustCompile("(?m)^Outcome: `([a-z_]+)`(?: — (.*))?$")
	mergeLineRE   = regexp.MustCompile(`(?m)^Merge: ([0-9a-f]{7,40})`)
	runLineRE     = regexp.MustCompile(`(?m)^Run: (\S+)`)
	approverRE    = regexp.MustCompile(`(?m)^Approver: @?(\S+)`)
	runURLRE      = regexp.MustCompile(`^https?://[^/]+/([^/]+)/([^/]+)/actions/runs/(\d+)(?:[/?#]|$)`)
)

// outcome is what an outcome comment says.
type outcome struct {
	phase, id, detail, sha, url, approver string
	pendingWhy                            string
	at                                    time.Time
}

// outcomeOf reads the outcome comment: the terminal phase, the outcome
// id, the detail, the merge sha, the run url, the approver.
func outcomeOf(c model.Comment) (outcome, bool) {
	m := outcomeHeadRE.FindStringSubmatch(c.Body)
	if m == nil {
		return outcome{}, false
	}
	o := outcome{at: c.CreatedAt}
	switch m[1] {
	case "Released":
		o.phase = PhaseReleased
	case "Release NOT RUN":
		o.phase = PhaseNotRun
	case "Release FAILED: merge refused":
		o.phase = PhaseRefused
	case "Release merged; the deploy is WAITING on an environment approval":
		o.phase, o.pendingWhy = PhasePending, PendingEnv
	case "Release merged; the deploy is WAITING: no deploy run has started yet":
		o.phase, o.pendingWhy = PhasePending, PendingNoRun
	case "Release merged; the deploy is WAITING: the deploy run is still running":
		o.phase, o.pendingWhy = PhasePending, PendingRunning
	case "Release FAILED VERIFICATION and was REVERTED at the runtime":
		o.phase = PhaseReverted
	case "Release UNVERIFIABLE":
		o.phase = PhaseUnverifiable
	default:
		o.phase = PhaseFailed
	}
	if l := outcomeLineRE.FindStringSubmatch(c.Body); l != nil {
		o.id, o.detail = l[1], strings.TrimSpace(l[2])
	}
	if l := mergeLineRE.FindStringSubmatch(c.Body); l != nil {
		o.sha = l[1]
	}
	if l := runLineRE.FindStringSubmatch(c.Body); l != nil {
		o.url = l[1]
	}
	if l := approverRE.FindStringSubmatch(c.Body); l != nil {
		o.approver = l[1]
	}
	return o, true
}

// fromJob reports whether an outcome comment is the release job's, not
// a person's (or another bot's) words in its shape: it is posted by a
// bot (a [bots] login or the window's conductor bot), and its Run: line
// names an Actions run of the manifest repo (any repo's run while the
// manifest repo is not known yet). Anyone can post "## Released"; only
// the job posts it with its own run. w.mu is held by the caller.
func (w *Workflow) fromJob(c model.Comment, o outcome) bool {
	login := c.Author.Login
	bot := w.bots.IsBot(login)
	if !bot && w.win != nil && w.win.ConductorBot != "" {
		bot = config.IsLogin(login, w.win.ConductorBot)
	}
	if !bot {
		return false
	}
	m := runURLRE.FindStringSubmatch(o.url)
	if m == nil {
		return false
	}
	target := w.manifestTarget
	if target.IsZero() && w.win != nil {
		target = w.win.ManifestRepo
	}
	return target.IsZero() || (strings.EqualFold(m[1], target.Owner) && strings.EqualFold(m[2], target.Name))
}

// isNowCommand reports whether c is a release-now command that counts:
// the command's grammar, posted by an approver of pr (an approving
// review), the viewer, or a bot (a [bots] login or the window's
// conductor bot). Anyone can type the command; a stranger's would read
// as the release on its way, block A, and be offered for a dispatch the
// bot then refuses. w.mu is held by the caller.
func (w *Workflow) isNowCommand(pr *model.PR, c model.Comment) bool {
	if w.nowRE == nil || !w.nowRE.MatchString(strings.TrimSpace(c.Body)) {
		return false
	}
	login := c.Author.Login
	if login == "" {
		return false
	}
	if w.bots.IsBot(login) || (w.me != "" && strings.EqualFold(login, w.me)) {
		return true
	}
	if w.win != nil && w.win.ConductorBot != "" && config.IsLogin(login, w.win.ConductorBot) {
		return true
	}
	if pr == nil {
		return false
	}
	// a row read without its reviews (GitHub nulled the full node: the
	// fallback fields carry none) cannot tell an approver: the dispatcher
	// checked the author when the command was posted, so it counts
	if len(pr.Opinions.Nodes)+len(pr.LatestReviews.Nodes)+len(pr.Reviews.Nodes) == 0 {
		return true
	}
	// an approver is someone who approved: their approval may since have
	// been dismissed (a re-cut, a window re-queue), the command stands
	for _, r := range pr.Opinions.Nodes {
		if strings.EqualFold(r.Author.Login, login) && r.State == "APPROVED" {
			return true
		}
	}
	for _, r := range pr.LatestReviews.Nodes {
		if strings.EqualFold(r.Author.Login, login) && (r.State == "APPROVED" || r.State == "DISMISSED") {
			return true
		}
	}
	for _, r := range pr.Reviews.Nodes {
		if strings.EqualFold(r.Author.Login, login) && (r.State == "APPROVED" || r.State == "DISMISSED") {
			return true
		}
	}
	return false
}

// verifyingHeadRE is the release job's word at deploy success, before
// the settle and the alarm check: not an outcome (outcome headings all
// start "## Release"), only a time for the settle meter. runAnyRE finds
// the run link it carries.
var (
	verifyingHeadRE = regexp.MustCompile(`(?m)^## Deployed — verifying\s*$`)
	runAnyRE        = regexp.MustCompile(`https?://[^/\s)]+/[^/\s)]+/[^/\s)]+/actions/runs/\d+`)
)

// verifyingOf is when a comment says the release deployed and is being
// verified: the "## Deployed — verifying" heading, posted by a bot, with
// a link to a run of the manifest repo (the same trust as an outcome).
// w.mu is held by the caller.
func (w *Workflow) verifyingOf(c model.Comment) (time.Time, bool) {
	if !verifyingHeadRE.MatchString(c.Body) {
		return time.Time{}, false
	}
	u := runAnyRE.FindString(c.Body)
	if u == "" || !w.fromJob(c, outcome{url: u}) {
		return time.Time{}, false
	}
	return c.CreatedAt, true
}

// The release lane's words on a release it queued: "**Held:** <cause>,
// so this release did not start (<rule>). ...", "**Held:** the release
// lane crashed (...) before it reached this release. ...", "**Resumed:**
// the release lane picked this release up again ..." and "**Waiting:**
// <after> is `deploy_pending`: ...".
var (
	laneHeldRE    = regexp.MustCompile(`(?m)^\*\*Held:\*\*\s*([^\n]+)`)
	laneResumedRE = regexp.MustCompile(`(?m)^\*\*Resumed:\*\*`)
	laneWaitingRE = regexp.MustCompile("(?m)^\\*\\*Waiting:\\*\\*\\s*`?([^`\\s]+)`?[^\\n]*? is `?deploy_pending`?")
)

// laneWord is the release lane's newest word on a release.
type laneWord struct {
	kind    string // "held", "resumed", "waiting"
	cause   string // held: the lane's cause, its first clause; waiting: what it waits behind
	resumes bool   // held by a crash, and the lane resumes it with no new command
	at      time.Time
}

// laneWordOf is the newest lane word a bot posted at or after since, or
// nil. w.mu is held by the caller.
func (w *Workflow) laneWordOf(comments []model.Comment, since time.Time) *laneWord {
	var out *laneWord
	var at time.Time
	for _, c := range comments {
		if c.CreatedAt.Before(since) || (out != nil && c.CreatedAt.Before(at)) {
			continue
		}
		login := c.Author.Login
		if !w.bots.IsBot(login) && (w.win == nil || !config.IsLogin(login, w.win.ConductorBot)) {
			continue
		}
		var lw *laneWord
		switch {
		case laneResumedRE.MatchString(c.Body):
			lw = &laneWord{kind: "resumed"}
		case laneWaitingRE.MatchString(c.Body):
			lw = &laneWord{kind: "waiting", cause: laneWaitingRE.FindStringSubmatch(c.Body)[1]}
		case laneHeldRE.MatchString(c.Body):
			body := laneHeldRE.FindStringSubmatch(c.Body)[1]
			lw = &laneWord{kind: "held", cause: laneCause(body)}
			lw.resumes = strings.HasPrefix(lw.cause, "the release lane crashed") && strings.Contains(c.Body, "with no new")
		}
		if lw != nil {
			lw.at = c.CreatedAt
			out, at = lw, c.CreatedAt
		}
	}
	return out
}

// laneItemRE is a lane item id: rel:<owner/>repo#N.
var laneItemRE = regexp.MustCompile(`^rel:(?:[\w.-]+/)?([\w.-]+)#(\d+)$`)

// settledSince reports whether the release a lane item id names is
// followed here and has an outcome other than a waiting deploy since at
// (a label-only ending has no time and counts). w.mu is held by the
// caller.
func (w *Workflow) settledSince(id string, at time.Time) bool {
	m := laneItemRE.FindStringSubmatch(id)
	if m == nil {
		return false
	}
	n, _ := strconv.Atoi(m[2])
	for _, t := range w.progress {
		if t.number != n || !strings.EqualFold(t.repo.Name, m[1]) {
			continue
		}
		p := t.cur
		if p.Terminal && p.Phase != PhasePending && (p.Since.IsZero() || !p.Since.Before(at)) {
			return true
		}
	}
	return false
}

// laneCause is a hold's cause, its first clause: up to ", so this
// release", " before it reached" or a parenthesis, without backticks.
func laneCause(s string) string {
	s = strings.ReplaceAll(s, "`", "")
	for _, cut := range []string{", so this release", " before it reached", " ("} {
		if i := strings.Index(s, cut); i > 0 {
			s = s[:i]
		}
	}
	return text.Ellip(strings.TrimSuffix(strings.TrimSpace(s), "."), 140)
}

// refusedREFor is the dispatcher's refusal of the command.
func refusedREFor(cmd string) *regexp.Regexp {
	if cmd == "" {
		cmd = "/release-now"
	}
	return regexp.MustCompile(`^\*\*` + regexp.QuoteMeta(cmd) + ` refused:\*\* (.*)`)
}

// derive turns everything known about a release into its progress.
// The newest signal wins: an outcome comment, unless a command or a run
// came after it (a re-dispatch); the run, by its steps; the labels; the
// manifest item; the command. A finished release's UpdatedAt is when it
// finished, so its clocks stop. w.mu is held by the caller.
func (w *Workflow) derive(pr *model.PR, t *track, now time.Time) Progress {
	p := w.deriveAt(pr, t, now)
	if p.Terminal && !p.Since.IsZero() {
		p.UpdatedAt = p.Since
	}
	return p
}

func (w *Workflow) deriveAt(pr *model.PR, t *track, now time.Time) Progress {
	p := Progress{UpdatedAt: now}
	var cmdAt, refusedAt time.Time
	var refusedWhy string
	var out *outcome
	var ignored *model.Comment
	refRE := w.refusedRE
	for i, c := range t.comments {
		if o, ok := outcomeOf(c); ok {
			switch {
			case !w.fromJob(c, o):
				if ignored == nil || c.CreatedAt.After(ignored.CreatedAt) {
					ignored = &t.comments[i]
				}
			case out == nil || o.at.After(out.at):
				oc := o
				out = &oc
			}
		}
		if w.isNowCommand(pr, c) && c.CreatedAt.After(cmdAt) {
			cmdAt = c.CreatedAt
		}
		if m := refRE.FindStringSubmatch(c.Body); m != nil && c.CreatedAt.After(refusedAt) {
			refusedAt, refusedWhy = c.CreatedAt, strings.TrimSpace(m[1])
		}
	}
	if !t.nowPostedAt.IsZero() && t.nowPostedAt.After(cmdAt) {
		cmdAt = t.nowPostedAt
	}
	// a command posted after the outcome asks for another flight: the old
	// outcome is history
	if out != nil && cmdAt.After(out.at) {
		out = nil
	}
	// when the release was sent on its way: for one that waited in the
	// release lane, when it left the lane (the derive that sees it leave
	// starts it now)
	if !cmdAt.IsZero() {
		p.Started = cmdAt
		switch {
		case t.laneLeft.After(cmdAt):
			p.Started = t.laneLeft
		case t.cur.Phase == PhaseLaneQueued:
			p.Started = now
		}
	}
	if ignored != nil && (out == nil || ignored.CreatedAt.After(out.at)) && !cmdAt.After(ignored.CreatedAt) {
		who := ignored.Author.Login
		if who == "" {
			who = "someone"
		}
		p.Ignored = "@" + who + " posted an outcome with no release-job run behind it — not believed"
	}
	// a command posted after a finished run asks for another run: the old
	// one is history, and the listing will find the new one
	run := t.run
	if run != nil && run.Status == "completed" && cmdAt.After(run.CreatedAt) {
		run = nil
	}
	if run != nil && p.Started.IsZero() {
		p.Started = run.CreatedAt
	}
	if t.item != nil {
		p.Night = t.item.Night
		if st, err := time.Parse(time.RFC3339, t.item.StartUTC); err == nil {
			p.SlotAt = st
		}
		p.SlotEstimate, p.Ahead = t.item.StartIsEstimate, t.item.Ahead
		p.SettleSecs, p.BudgetSecs = t.item.SettleSecs, t.item.TSecs
	}
	// the release job's "deployed, verifying" word, after the command
	// (a re-dispatch's run starts over)
	for _, c := range t.comments {
		if at, ok := w.verifyingOf(c); ok && !at.Before(cmdAt) && at.After(p.VerifyingAt) {
			p.VerifyingAt = at
		}
	}
	if run != nil {
		p.RunID, p.RunAttempt, p.RunURL = run.ID, run.RunAttempt, run.HTMLURL
		if t.job != nil {
			p.RunAttempt = t.job.RunAttempt
			phase := PhaseSetup
			for _, s := range t.job.Steps {
				phase = stepPhaseAfter(s.Name, phase)
				p.Steps = append(p.Steps, Step{Name: s.Name, Phase: phase, Status: s.Status, Conclusion: s.Conclusion, StartedAt: s.StartedAt, CompletedAt: s.CompletedAt})
			}
		}
	}
	p.MergeSHA = MergeSHA(pr)
	if dep, ok := pr.Get(ExtDeploy).(deploys.State); ok {
		p.DeployTotal = len(dep.Runs)
		for _, r := range dep.Runs {
			if r.Style == deploys.Chip["done"] {
				p.DeployDone++
			}
		}
	}
	if t.pollErr != "" {
		p.PollErr = t.pollErr + " — retrying"
		if t.infraOff {
			p.PollErr = t.pollErr + " — following the PR's labels and comments only"
		}
	}

	runNewer := run != nil && (out == nil || run.CreatedAt.After(out.at))
	switch {
	case out != nil && !runNewer:
		p.Phase, p.Terminal, p.Source = out.phase, true, "comment"
		p.Outcome, p.Detail, p.Since = out.id, out.detail, out.at
		if out.sha != "" {
			p.MergeSHA = out.sha
		}
		if out.url != "" && p.RunURL == "" {
			p.RunURL = out.url
		}
		p.Approver, p.PendingWhy = out.approver, out.pendingWhy
		if p.Started.IsZero() {
			p.Started = out.at
		}
		if p.Phase == PhasePending && w.win != nil {
			// the comment stays; the labels say how it ended once someone
			// swaps window:pending by hand (the settle's own comment, newer,
			// wins above)
			switch {
			case w.win.AppliedLabel != "" && pr.Labels.Has(w.win.AppliedLabel):
				p.Phase, p.Outcome, p.PendingWhy = PhaseReleased, "verified", ""
			case w.win.RevertedLabel != "" && pr.Labels.Has(w.win.RevertedLabel):
				p.Phase, p.PendingWhy = PhaseReverted, ""
			case w.win.FailedLabel != "" && pr.Labels.Has(w.win.FailedLabel):
				p.Phase, p.PendingWhy = PhaseFailed, ""
			}
		}
		if p.Phase == PhaseReverted {
			p.FailPhase = PhaseVerifying
		}
		return p
	case run != nil:
		w.fromRun(&p, run, t.job)
		if p.Terminal {
			return p
		}
		return w.timeout(p, now)
	}
	// no run to speak of
	if !refusedAt.IsZero() && refusedAt.After(cmdAt) {
		if pr.State == "MERGED" && pr.MergedAt != nil && pr.MergedAt.After(refusedAt) {
			// merged after the refusal, so not by the release job: the
			// row must not read refused (it is merged), nor released
			// (nothing verified it)
			p.Phase, p.Terminal, p.Source, p.Since = PhaseBypassed, true, "merge", *pr.MergedAt
			p.Detail = "merged after the release job refused it, outside the release job: nothing verified it"
			if refusedWhy != "" {
				p.Detail += " (refused: " + refusalShort(refusedWhy) + ")"
			}
			return p
		}
		p.Phase, p.Terminal, p.Source, p.Detail, p.Since = PhaseRefused, true, "comment", refusedWhy, refusedAt
		p.Outcome = "refused"
		return p
	}
	if w.win != nil {
		switch {
		case w.win.AppliedLabel != "" && pr.Labels.Has(w.win.AppliedLabel):
			p.Phase, p.Terminal, p.Source, p.Outcome = PhaseReleased, true, "label", "verified"
			return p
		case w.win.RevertedLabel != "" && pr.Labels.Has(w.win.RevertedLabel):
			p.Phase, p.Terminal, p.Source, p.Outcome = PhaseReverted, true, "label", "reverted"
			return p
		case w.win.FailedLabel != "" && pr.Labels.Has(w.win.FailedLabel):
			p.Phase, p.Terminal, p.Source = PhaseFailed, true, "label"
			return p
		case w.win.PendingLabel != "" && pr.Labels.Has(w.win.PendingLabel):
			p.Phase, p.Terminal, p.Source, p.Outcome = PhasePending, true, "label", "deploy_pending"
			return p
		}
	}
	if !p.VerifyingAt.IsZero() && !w.itemEnded(p, t.item, now) {
		// the run is out of sight, but the release job said the deploy
		// succeeded (newer than any outcome, or there would be one): it
		// settles, then reads the alarms
		p.Phase, p.Source, p.Since = PhaseVerifying, "comment", p.VerifyingAt
		p.Detail = "deployed; verifying"
		if p.Started.IsZero() {
			p.Started = p.VerifyingAt
		}
		return w.timeout(p, now)
	}
	if w.cfg.ServerLane && pr.State != "MERGED" {
		// the release lane's labels: waiting its turn (no run yet: a run,
		// an outcome or a refusal seen above wins), or held because one
		// ahead did not verify. Before the manifest item and the window's
		// scheduled label: a release the lane has taken is no longer the
		// window's, whatever its slot says.
		// a command this session just posted re-queues a held release:
		// the label lags the manifest repo's enqueue by a minute or so
		justPosted := !t.nowPostedAt.IsZero() && now.Sub(t.nowPostedAt) < laneRelabelLag
		// the lane's own word says why it holds, and a resume after a
		// crash clears the hold before the label follows
		word := w.laneWordOf(t.comments, cmdAt)
		resumed := word != nil && word.kind == "resumed"
		if l := w.cfg.LaneHeldLabel; l != "" && pr.Labels.Has(l) && !justPosted && !resumed {
			p.Phase, p.Terminal, p.Source = PhaseHeld, true, "label"
			p.Detail = "a release ahead of it in the lane did not verify — its approval stands; A releases it again"
			if word != nil && word.kind == "held" && word.cause != "" {
				p.Detail = word.cause + " — its approval stands; A releases it again"
				if word.resumes {
					p.LaneResumes = true
					p.Detail = word.cause + " — its command stands: a re-run of the lane resumes it, no new command"
				}
			}
			return p
		}
		if l := w.cfg.LaneQueuedLabel; resumed || (l != "" && pr.Labels.Has(l)) {
			p.Phase, p.Source, p.Since = PhaseLaneQueued, "label", cmdAt
			if p.Since.IsZero() {
				p.Since = t.firstSeen
			}
			p.Detail = "the release lane runs it after the releases ahead of it, one at a time"
			switch {
			case resumed:
				p.Detail = "the release lane resumed it after its crash; it starts at its turn"
			case word != nil && word.kind == "waiting" && !w.settledSince(word.cause, word.at):
				// until the one ahead has its verdict
				p.Detail = "waiting behind " + word.cause + " (deploy pending)"
			}
			return p
		}
	}
	if t.item != nil {
		// a release the window left behind (bumped, rolled) that was sent
		// NOW since: the command is the newer news, not the item
		q := p
		if ph, ok := w.fromItem(&q, t.item, now); ok && !((ph == PhaseBumped || ph == PhaseRolled) && !cmdAt.IsZero()) {
			p = q
			if (ph == PhaseScheduled || ph == PhaseWaitingSlot) && cmdAt.IsZero() && workflow.HeadMoved(t.item.HeadSHA, pr.HeadRefOid) {
				// re-cut after the freeze: the freeze froze the old head,
				// so the slot will not run it; release NOW is the way tonight
				p.Phase, p.Terminal, p.Detail = PhaseRolled, true, RecutDetail
				return p
			}
			if !p.Terminal && ph != PhaseScheduled && ph != PhaseWaitingSlot {
				return w.timeout(p, now)
			}
			return p
		}
	}
	if w.win != nil && w.win.RolledLabel != "" && pr.Labels.Has(w.win.RolledLabel) && cmdAt.IsZero() {
		p.Phase, p.Terminal, p.Source = PhaseRolled, true, "label"
		return p
	}
	if w.win != nil && w.win.ScheduledLabel != "" && pr.Labels.Has(w.win.ScheduledLabel) {
		p.Phase, p.Source, p.Since = PhaseScheduled, "label", t.firstSeen
		if p.Started.IsZero() {
			p.Started = t.firstSeen
		}
		return p
	}
	if pr.State == "MERGED" && !cmdAt.IsZero() {
		// the run is out of sight (or merged by hand after a dispatch
		// failed): the app repo's own runs say what the deploy does
		if dep, ok := pr.Get(ExtDeploy).(deploys.State); ok {
			p.Source = "deploy"
			switch dep.Phase {
			case "waiting", "running", "stuck":
				p.Phase = PhaseDeploying
			case "failed":
				p.Phase, p.Terminal, p.Detail = PhaseFailed, true, "a deploy run failed"
			case "done":
				p.Phase, p.Detail = PhaseVerifying, "deploy runs done; waiting for the outcome"
			default:
				p.Phase = PhaseMerging
			}
			if pr.MergedAt != nil {
				p.Since = *pr.MergedAt
			}
			if p.Terminal {
				return p
			}
			return w.timeout(p, now)
		}
	}
	if !cmdAt.IsZero() {
		if t.notTold && cmdAt.Equal(t.nowPostedAt) {
			// nothing will pick it up: no spinner, no clock, no timeout;
			// still followed, so a merge by hand or a re-fire moves it on
			p.Phase, p.Source, p.Since = PhaseNotTold, "command", cmdAt
			p.Detail = "the manifest repo was not told — M merges it by hand, or a fires the dispatch again"
			if pr.State == "MERGED" {
				p.Detail = "merged by hand — no release job will post an outcome"
			}
			return p
		}
		p.Phase, p.Source, p.Since = PhaseDispatched, "command", cmdAt
		return w.timeout(p, now)
	}
	return Progress{} // nothing in flight
}

// fromRun fills the phase from the run and its job.
func (w *Workflow) fromRun(p *Progress, run *model.WorkflowRun, job *model.WorkflowJob) {
	p.Source = "run"
	if run.Status == "completed" && (job == nil || job.Status == "completed") {
		p.Terminal = true
		p.Since = run.UpdatedAt
		if job != nil && !job.CompletedAt.IsZero() {
			p.Since = job.CompletedAt
		}
		switch run.Conclusion {
		case "success":
			p.Phase, p.Outcome = PhaseReleased, "verified"
		case "cancelled":
			p.Phase = PhaseCanceled
		default:
			p.Phase = PhaseFailed
			if s := failedStep(p.Steps); s != nil {
				p.Detail, p.FailPhase = "at "+s.Phase, s.Phase
			}
		}
		return
	}
	// in progress: the first running step says the phase
	var cur *Step
	for i := range p.Steps {
		if p.Steps[i].Status == "in_progress" {
			cur = &p.Steps[i]
			break
		}
	}
	if cur == nil {
		// between steps, or the job has not started: the last done one
		for i := len(p.Steps) - 1; i >= 0; i-- {
			if p.Steps[i].Status == "completed" && p.Steps[i].Conclusion != "skipped" {
				cur = &p.Steps[i]
				break
			}
		}
	}
	if cur == nil {
		p.Phase, p.Detail, p.Since = PhaseSetup, "run "+statusWords(run.Status, "queued"), run.CreatedAt
		return
	}
	p.Phase, p.Detail, p.Since = cur.Phase, cur.Name, cur.StartedAt
}

// statusWords is an API status in words (in_progress → in progress), or
// def when empty.
func statusWords(s, def string) string {
	if s == "" {
		return def
	}
	return strings.ReplaceAll(s, "_", " ")
}

func failedStep(steps []Step) *Step {
	for i := range steps {
		if steps[i].Conclusion == "failure" || steps[i].Conclusion == "timed_out" {
			return &steps[i]
		}
	}
	return nil
}

// RecutDetail is the detail of a release rolled because its head moved
// after the freeze froze it.
const RecutDetail = "re-cut after the freeze: the slot runs the frozen head, not this one; release NOW after the window, or approve again for a later night"

// fromItem fills the phase from the manifest item's status on a window
// night. ok is false when the status says nothing useful.
func (w *Workflow) fromItem(p *Progress, it *workflow.ManifestItem, now time.Time) (string, bool) {
	s := strings.TrimSpace(it.Status)
	ls := strings.ToLower(s)
	p.Source, p.Detail = "manifest", s
	switch {
	case strings.EqualFold(it.Flag, "bumped") && (s == "" || strings.HasPrefix(ls, "bumped")),
		strings.HasPrefix(ls, "bumped"):
		p.Phase, p.Terminal = PhaseBumped, true
	case strings.HasPrefix(ls, "verified"):
		p.Phase, p.Terminal, p.Outcome = PhaseReleased, true, "verified"
	case strings.HasPrefix(ls, "failed"):
		p.Phase, p.Terminal = PhaseFailed, true
	case strings.HasPrefix(ls, "pending"):
		p.Phase, p.Terminal, p.Outcome = PhasePending, true, "deploy_pending"
	case strings.HasPrefix(ls, "refused"):
		p.Phase, p.Terminal = PhaseRefused, true
	case strings.HasPrefix(ls, "cancelled"):
		p.Phase, p.Terminal = PhaseCanceled, true
	case strings.HasPrefix(ls, "rolled"):
		p.Phase, p.Terminal = PhaseRolled, true
	case strings.HasPrefix(ls, "unfinished"):
		p.Phase, p.Terminal = PhaseLost, true
	case strings.HasPrefix(ls, "dispatched"):
		p.Phase = PhaseDispatched
		// when it was sent: the manifest says, else (an older manifest)
		// its slot, which an event-driven lane may beat
		sent := p.SlotAt
		if d, err := time.Parse(time.RFC3339, it.DispatchedUTC); err == nil {
			sent = d
		}
		if p.Started.IsZero() || sent.After(p.Started) {
			p.Started = sent
		}
		p.Since = sent
	case strings.HasPrefix(ls, "run cancelled"):
		p.Phase, p.Terminal = PhaseCanceled, true
	case strings.HasPrefix(ls, "run "):
		p.Phase, p.Terminal = PhaseFailed, true // "run <conclusion> — …"
	case strings.HasPrefix(ls, "waiting"):
		p.Phase, p.Since = PhaseWaitingSlot, p.SlotAt
	case s == "":
		switch {
		case it.StartIsEstimate && it.Ahead != "":
			// an estimate: it goes once the item ahead is final, however
			// long that runs
			p.Phase, p.Detail = PhaseScheduled, "after "+it.Ahead
			if !p.SlotAt.IsZero() {
				p.Since = p.SlotAt
			}
		case it.StartIsEstimate && !p.SlotAt.IsZero() && now.After(p.SlotAt):
			p.Phase, p.Detail, p.Since = PhaseWaitingSlot, "estimated start passed, no run yet", p.SlotAt
		case !p.SlotAt.IsZero() && now.After(p.SlotAt):
			p.Phase, p.Detail, p.Since = PhaseWaitingSlot, "slot passed, no run yet", p.SlotAt
		default:
			p.Phase, p.Detail = PhaseScheduled, ""
			if !p.SlotAt.IsZero() {
				p.Since = p.SlotAt
			}
		}
	default:
		return "", false
	}
	if p.Started.IsZero() {
		p.Started = p.SlotAt
	}
	return p.Phase, true
}

// itemEnded reports a manifest item whose status is an ending: it is
// newer news than a "deployed, verifying" comment.
func (w *Workflow) itemEnded(p Progress, it *workflow.ManifestItem, now time.Time) bool {
	if it == nil {
		return false
	}
	q := p
	ph, ok := w.fromItem(&q, it, now)
	return ok && Terminal(ph)
}

// timeout turns a release that has been in flight too long into lost,
// as of the moment the timeout ran out.
func (w *Workflow) timeout(p Progress, now time.Time) Progress {
	limit := w.progressTimeout()
	if !p.Started.IsZero() && now.Sub(p.Started) > limit {
		p.Phase, p.Terminal = PhaseLost, true
		p.Detail = "no outcome after " + deploys.FmtSecs(limit)
		p.Since = p.Started.Add(limit)
	}
	return p
}

// ---- the window's manifest item ----

// noteItems (UI goroutine, from AfterApply) copies the window's manifest
// item onto each tracked release and re-derives it.
func (w *Workflow) noteItems(app workflow.App, st *State) {
	prov, _ := app.State(WindowName).(workflow.ManifestItemProvider)
	now := app.Now()
	target := w.manifestRepo(app) // the poll has no app; it reads this
	w.mu.Lock()
	defer w.mu.Unlock()
	w.manifestTarget = target
	for id, t := range w.progress {
		pr := st.Find(id)
		if pr == nil {
			continue
		}
		if prov != nil {
			if it, ok := prov.ManifestItem(t.repo.Name, t.number); ok {
				cp := it
				t.item = &cp
			}
		}
		t.set(w.derive(pr, t, now))
		t.show(app.Fx(), pr)
	}
}

// ScheduledForWindow lists the releases on a manifest (the scheduled
// label), so the window workflow keeps reading manifests for them.
func (s *State) ScheduledForWindow() []*model.PR {
	if s == nil || s.scheduledLabel == "" {
		return nil
	}
	var out []*model.PR
	for _, p := range s.Releases {
		if p.Labels.Has(s.scheduledLabel) {
			out = append(out, p)
		}
	}
	return out
}

// ---- chip text ----

// progressChip is the kind chip of a release in flight.
func (w *Workflow) progressChip(p Progress, now time.Time) string {
	return w.progressChipText(p, deploys.FmtSecs(p.Elapsed(now)))
}

// progressChipText is the chip with el as the phase's clock.
func (w *Workflow) progressChipText(p Progress, el string) string {
	switch p.Phase {
	case PhaseScheduled:
		if !p.SlotAt.IsZero() && w.win != nil {
			if p.SlotEstimate {
				return "scheduled est. " + w.win.Local().In(p.SlotAt).Format("15:04")
			}
			return "scheduled " + w.win.Local().In(p.SlotAt).Format("15:04")
		}
		return "scheduled"
	case PhaseWaitingSlot:
		if p.SlotEstimate && strings.HasPrefix(p.Detail, "waiting for rel:") {
			return "waiting in lane"
		}
		return "waiting for slot"
	case PhaseDispatched:
		return "dispatched " + el
	case PhaseLaneQueued:
		return "queued in lane " + el
	case PhaseHeld:
		if p.LaneResumes {
			return "held · lane crashed"
		}
		return "held · A"
	case PhaseNotTold:
		if p.MergeSHA != "" {
			return "merged by hand"
		}
		return markErr() + "not told · M"
	case PhaseDeploying:
		if p.DeployTotal > 0 {
			return fmt.Sprintf("deploying %d/%d · %s", p.DeployDone, p.DeployTotal, el)
		}
		return "deploying " + el
	case PhaseReleased:
		return markOK() + "released"
	case PhasePending:
		switch p.PendingWhy {
		case PendingNoRun:
			return "deploy waiting: no deploy run yet"
		case PendingRunning:
			return "deploy still running"
		}
		return "deploy waiting · D"
	case PhaseReverted:
		return markErr() + "reverted"
	case PhaseFailed:
		return markErr() + "release FAILED"
	case PhaseBypassed:
		return markErr() + "merged, not released"
	case PhaseRefused:
		return markErr() + "release refused"
	case PhaseCanceled:
		return "release canceled"
	case PhaseRolled:
		if p.Detail == RecutDetail {
			return "rolled · re-cut"
		}
		return p.Phase
	case PhaseUnverifiable, PhaseNotRun, PhaseBumped, PhaseLost:
		return p.Phase
	}
	return p.Phase + " " + el
}

// markOK and markErr lead a chip that ended: a check for released, a
// cross for a failure, so the outcome reads without the color.
func markOK() string  { return mark("ok") }
func markErr() string { return mark("err") }

func mark(name string) string {
	if g := glyphs.G(name); g != "" {
		return g + " "
	}
	return ""
}

// progressStyle is the chip style of a phase.
func progressStyle(p Progress) string {
	switch p.Phase {
	case PhaseReleased:
		return "chip.released"
	case PhasePending, PhaseNotTold:
		// it stands until someone acts: D approves the waiting deploy (a
		// wait that is not the viewer's is restyled by the chip), M merges
		// what the manifest repo was never told about
		return "chip.act"
	case PhaseBumped:
		// the next window takes it: A offers NOW, but nothing waits on it
		return "chip.rolled"
	case PhaseHeld:
		// it stands until the approver releases it again
		return "chip.act"
	case PhaseLaneQueued:
		return "chip.sched"
	case PhaseFailed, PhaseRefused, PhaseUnverifiable, PhaseBypassed, PhaseReverted:
		return "chip.fail"
	case PhaseRolled:
		return "chip.rolled"
	case PhaseNotRun, PhaseCanceled, PhaseLost:
		return "chip.state"
	case PhaseScheduled, PhaseWaitingSlot:
		return "chip.sched"
	}
	return "chip.queued"
}

// rowLive reports a release row whose chip moves between refreshes.
func (w *Workflow) rowLive(app workflow.App, row workflow.Row) bool {
	pr, ok := row.Item.(*model.PR)
	if !ok {
		return false
	}
	p, ok := w.progressOf(pr)
	return ok && p.Moving(app.Now())
}

var _ workflow.Poller = (*Workflow)(nil)

// pendingLabel and appliedLabel name the window's labels in a hint, the
// defaults when there is no window config.
func (w *Workflow) pendingLabel() string {
	if w.win != nil && w.win.PendingLabel != "" {
		return w.win.PendingLabel
	}
	return config.DefaultMaintenanceWindow().PendingLabel
}

// revertedNext is RevertedNext with the production branch filled in.
func (w *Workflow) revertedNext() string {
	b := w.cfg.ProductionBranch
	if b == "" {
		b = "the production branch"
	}
	return strings.ReplaceAll(RevertedNext, "{branch}", b)
}

func (w *Workflow) appliedLabel() string {
	if w.win != nil && w.win.AppliedLabel != "" {
		return w.win.AppliedLabel
	}
	return config.DefaultMaintenanceWindow().AppliedLabel
}
