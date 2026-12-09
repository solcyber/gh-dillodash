// Package ui is the dashboard: a Bubble Tea program whose model holds
// the state (list rows, detail lines, status, effects) and paints each
// frame onto a canvas. Actions that need answers (approve, comment,
// merge) run on their own goroutine and block on prompts the UI loop
// shows, so a flow reads top to bottom.
package ui

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/canvas"
	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/selfupdate"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/widgets"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TickMS is the frame interval while something animates (spinners,
// running CI); tickMS() stretches it when nothing does and idleWakeMS()
// sleeps to the next countdown boundary or the refresh.
const TickMS = 100

// Views.
const (
	ViewList     = "list"
	ViewDetail   = "detail"
	ViewFiles    = "files"
	ViewPatch    = "patch"
	ViewFortress = "fortress"
)

type sigEntry struct {
	updated time.Time
	failing bool
}

type trailEntry struct {
	row  int
	when float64
}

type glideEntry struct {
	from, to int
	start    float64
}

type mdKey struct {
	body string
	wrap int
	raw  bool
}

type detailStamp struct {
	ver   int
	width int
	raw   bool
}

type patchStamp struct {
	sel   int
	width int
}

type hit struct {
	line, start, end int
}

// Model is the dashboard state. One instance; Update and View run on the
// Bubble Tea goroutine, actions on their own goroutine, and both take mu.
// The refresh worker takes nothing: it captures what it needs when it
// starts and hands its result back as a message.
type Model struct {
	mu sync.Mutex

	cfg   *config.Config
	gh    ghapi.Client
	wf    *workflow.Set
	me    string
	repos []model.Repo
	// requested are the repos listed for my review requests only
	requested []model.Repo
	multi     bool
	// multiOwner: the review repos span owners, so refs carry the owner
	multiOwner bool
	host       string
	ctx        context.Context
	prog       *tea.Program
	ver        string

	fx         *fx.Fx
	w, h       int
	view       string
	drawn      string // what the last frame showed (view wipes)
	detailFrom string

	// list
	rows     []workflow.Row
	selected int
	listTop  int
	// listVisible is how many rows the list showed last frame (the
	// viewport hold in cursor.go keeps a row on its line)
	listVisible int
	// filtering: the / prompt is open; filterFrom is where the cursor
	// was when it opened, for Esc
	filtering  bool
	filterFrom cursorAnchor
	filterHad  bool
	showAll    bool
	filter     string
	allPRs     []*model.PR
	issues     []*model.Issue
	prs        []*model.PR // the filtered PRs shown

	// status
	loaded     bool
	errText    string
	bg         sync.WaitGroup // background goroutines (goBackground)
	errAt      float64        // fx.Now() when errText was said: a key read it only once it had been up a moment
	warn       string
	status     string
	statusKind string // "ok" | "warn" | "info"
	statusAt   float64
	// statusRow is the list row (identKey) an action was started on
	// when it set the status, "" for a status about no row (a refresh,
	// a workflow's poll, a key that is not about the row): moving off
	// that row clears it (cursorMoved).
	statusRow string
	// actionRow is the list row the action in flight was started on.
	actionRow string
	// actionAt is that row's place, which the action's reads of the
	// selection resolve (actionSelected), and actionPressed the row as it
	// was at the key; actionHeld says there is one. actionRead is set by
	// the action's first read, and actionLeft when that read found the row
	// gone or moved: the action is refused.
	actionAt      cursorAnchor
	actionPressed workflow.Row
	actionHeld    bool
	actionRead    bool
	actionLeft    bool
	msgSeq        int // bumped by every status or error message, so a pass can tell a workflow spoke
	// holdSeq is msgSeq when GitHub's wall last went up: a message since
	// outranks the hold on the status line (actions are never held)
	holdSeq int
	// refreshErrSeq is msgSeq when a refresh put its own error up: the
	// next clean refresh takes back that error, and no other
	refreshErrSeq int

	// refresh
	refreshing bool
	// polling is a workflow poll in flight; nextPollAt is when the next
	// one is due on the frame clock (0: nothing in flight to watch).
	// refreshSeq counts the refreshes applied: a poll that started before
	// the last one carries older news than the refresh did.
	polling       bool
	nextPollAt    float64
	refreshSeq    int
	refreshAgain  bool
	ciFlush       bool
	nextRefreshAt float64
	usage         *ghapi.Usage
	pulledIn      bool // a workflow pulled the next refresh in (RefreshSoon): counted apart
	// attention (attention.go): the terminal's focus as it last reported
	// it (focusKnown false: it never did), the last key, and whether the
	// refresh in flight is a catch-up after nobody watched
	focused, focusKnown bool
	lastInput           float64
	caughtUp            bool
	// fullyLoaded: a whole refresh (the workflows too) has landed once
	fullyLoaded bool
	// cursorPlaced: a key (or a restart's restore) put the cursor where
	// it is; until then it follows the head of "your turn" (cursor.go)
	cursorPlaced    bool
	lastRefresh     float64
	lastRefreshWall string
	clockLoc        *clock.Local  // the header clock's second zone; nil: no clock
	backoff         ghapi.Backoff // the refresh loop's failure cadence and GitHub's wall
	ci              *ghapi.CIFallback
	ahead           *aheadCache    // commits a head is ahead of a stale approval
	noReview        *noReviewCache // the PRs GitHub merges with no review (noreview.go)
	// listOnly: the first load's list is on screen but the rest of that
	// refresh (workflows, CI) has not landed; the keys that act wait
	// issuesListed is the issues section's count (the summary says the
	// same number as the section's header)
	issuesListed int
	listOnly     bool
	// listOnlyErr: the refresh that was to land the workflows failed;
	// the held keys say so instead of "a moment"
	listOnlyErr string
	// sigQuiet: the next noteDeltas takes the baseline without effects
	sigQuiet   bool
	ciClusters map[model.Ident]model.CICluster

	approvedByMe map[model.Ident]string // ident -> head SHA at the time
	// marks are the PRs m marked for a set approve: ident -> the head
	// and base on screen when it was marked (setapprove.go)
	marks map[model.Ident]markedAt
	// opened is the head and base each PR's detail showed when last
	// open: a mark takes only a diff the viewer opened
	opened map[model.Ident]markedAt
	// marksEscAt is when Esc last asked to clear the marks (a second
	// Esc soon after clears them)
	marksEscAt float64
	// orgShort: the last refresh's org search fell short (cut short or
	// failed), so this one reads the requested repos beside it
	orgShort bool

	// detail
	detail       any // *model.PR | *model.Issue
	detailKind   string
	detailListed *model.PR
	detailLines  []text.Line
	detailVer    int
	detailStamp  detailStamp
	// mdMemo keeps the open item's rendered markdown while only its live
	// card moves (a release in flight rebuilds the detail every frame);
	// any other change to the detail clears it.
	mdMemo         map[mdKey][]text.Line
	detailLoadedAt float64
	// detailPartial: the open detail is the list's copy, its full read
	// in flight; keys that act wait for it (detailread.go)
	detailPartial bool
	detailHeld    bool // a kept read shown whole, its re-read in flight: acting keys wait
	dcache        detailCache
	openSeq       int // the latest open; an older open's read only fills dcache
	reading       int // detail reads in flight
	prefetchFor   model.Ident
	prefetchGen   int
	prefetching   bool
	prefetchID    model.Ident // the item the prefetch in flight reads
	prefetchAt    float64     // when it set off
	adoptSeq      int         // an open waiting on that prefetch instead of a read of its own
	// pending: writes this session a refresh may not have read yet,
	// laid over the list (pending.go)
	pending map[model.Ident]*pendingEdit
	scroll  int
	raw     bool

	// files / patch
	files       []model.PRFile
	fileSel     int
	filesTop    int
	patchLines  []text.Line
	patchScroll int
	patchStamp  patchStamp

	// search
	searchQ   string
	searchCur int
	hits      []hit
	hitsKey   string

	overlay   string // "help" while ? is up
	msgTitle  string // the message overlay's title ("" = last message)
	modal     widgets.Modal
	modalDone chan struct{}
	users     map[model.Repo][]model.Actor

	// effects
	sig       map[model.Ident]sigEntry
	trail     []trailEntry
	glide     map[string]glideEntry
	lastKey   float64
	ambient   bool
	animating bool

	wfState map[string]any

	// refreshStamp names the last landed refresh (the fortress rebuilds
	// its map when it changes)
	refreshStamp string
	refreshGen   int
	agentPRs     []*model.PR // the agent section's PRs (they still need you)
	// canvas is the frame buffer View reuses between frames
	canvas *canvas.Canvas
	// the room (room.go): roomIn is whether the release window was open
	// at the last look, roomFlip whether W flipped the room since then,
	// roomInner the canvas the dashboard is drawn on behind the glass
	roomIn, roomFlip bool
	roomInner        *canvas.Canvas
	// tickGen is the frame clock's generation (retick orphans old ticks)
	tickGen int
	// helpTop is the help/message overlay's scroll offset; lastMsg the
	// last status or error, whole, for the e overlay
	helpTop int
	lastMsg string
	// manualPending: r was pressed, so the next landing says "refreshed at"
	manualPending bool

	// the running action, if any; quitArmedAt is when q was last pressed
	// during one (a second press within quitArmSecs quits anyway)
	action      bool
	quitArmedAt float64

	// tp scripts prompt answers in tests; sendFn replaces the program
	tp     *testPrompter
	sendFn func(tea.Msg)

	fortress *fortressState

	deployCache deploys.Cache

	// the build check: updater reads the latest release, upd is its
	// last answer, checking while one is in flight
	updater  Updater
	upd      selfupdate.Status
	checking bool
	// the background install, once per release; a restart asked for
	// while an action ran; the restart R requested; where the last
	// restart left off
	installing       bool
	installErr       string
	installTried     string
	dlFails          int    // downloads of dlFailsFor that failed
	dlFailsFor       string // the release dlFails counts
	nextBuildCheckAt float64
	restartQueued    bool
	// the config's source (config pull) and a newer blob sha there
	cfgSource      config.Source
	cfgNewer       string
	cfgChecking    bool
	nextCfgCheckAt float64
	restartTo      *Restore
	restore        *Restore
}

// Options build a Model.
type Options struct {
	Config    *config.Config
	GH        ghapi.Client
	Workflows *workflow.Set
	Me        string
	Host      string
	Version   string
	// Updater checks for a newer release (nil: no check, as in the demo
	// and the screenshots).
	Updater Updater
	// Restore is where a restart left off (nil on a fresh start).
	Restore *Restore
	// WhatsNew, when set, opens over the dashboard once at start (the
	// first run of a release that changes how it is used).
	WhatsNew string
	// Usage is the client's request count and GitHub's budget headers
	// (nil: the header falls back to the GraphQL list's own read).
	Usage *ghapi.Usage
}

// New makes the model; Run starts it.
func New(ctx context.Context, o Options) *Model {
	repos := o.Config.Reviews.Repos
	all := o.Config.Reviews.All()
	m := &Model{
		cfg:             o.Config,
		gh:              o.GH,
		wf:              o.Workflows,
		me:              o.Me,
		repos:           repos,
		requested:       o.Config.Reviews.Requested,
		multi:           o.Config.Reviews.Multi() || len(all) > 1,
		multiOwner:      spansOwners(all) || orgsSpanOwners(all, o.Config.Reviews.RequestedOrgs),
		host:            o.Host,
		ctx:             ctx,
		ver:             o.Version,
		updater:         o.Updater,
		focused:         true,
		lastInput:       fx.Now(),
		usage:           o.Usage,
		restore:         o.Restore,
		upd:             selfupdate.Status{Running: o.Version},
		fx:              fx.New(),
		view:            ViewList,
		detailFrom:      ViewList,
		statusKind:      "info",
		ci:              &ghapi.CIFallback{Recheck: time.Duration(o.Config.Reviews.CIRecheckSecs) * time.Second},
		backoff:         ghapi.Backoff{Refresh: time.Duration(o.Config.Display.RefreshSecs) * time.Second},
		deployCache:     deploys.Cache{StuckAfter: deployStuck(o.Config), IsBot: botCheck(o.Config), AutoGrace: deployAutoGrace(o.Config), NoRunnerAfter: deployNoRunner(o.Config)},
		ciClusters:      map[model.Ident]model.CICluster{},
		approvedByMe:    map[model.Ident]string{},
		ahead:           &aheadCache{},
		noReview:        &noReviewCache{},
		users:           map[model.Repo][]model.Actor{},
		glide:           map[string]glideEntry{},
		wfState:         map[string]any{},
		lastKey:         fx.Now(),
		lastRefreshWall: "never",
		w:               80,
		h:               24,
	}
	if m.wf == nil {
		m.wf, _ = workflow.NewSet(nil)
	}
	if o.Config.Display.Clock {
		m.clockLoc = o.Config.Display.ClockLocal()
	}
	if o.WhatsNew != "" {
		m.lastMsg, m.overlay, m.helpTop, m.msgTitle = o.WhatsNew, "message", 0, "what's new"
	}
	return m
}

// ---- status line (the newest message wins) ----

// setStatus sets an info message; it supersedes (clears) an older error.
// A message stays up for ToastSecs, or until a newer one replaces it.
func (m *Model) setStatus(msg string) {
	m.status = msg
	m.statusRow = ""
	if m.action {
		m.statusRow = m.actionRow
	}
	m.statusKind = "info"
	m.statusAt = fx.Now()
	if msg != "" {
		m.errText = ""
		m.lastMsg = msg
		m.msgSeq++
		m.fx.Start("toast", 0.25, nil)
	}
}

// cursorMoved: the list cursor left row was. A message an action on
// that row left ("deploy #412 has no jobs yet") no longer applies, so
// it goes and the hint line says what the new row waits on. What is
// about no row stays: a "next" step a workflow points at, a refusal
// from a poll, a spinner, an error.
func (m *Model) cursorMoved(was int) {
	if m.selected == was || m.status == "" || m.statusRow == "" || was < 0 || was >= len(m.rows) {
		return
	}
	if m.statusKind == "spin" || m.statusKind == "next" {
		return
	}
	if identKey(m.rows[was].Ident()) == m.statusRow {
		m.status, m.statusRow = "", ""
	}
}

// ackText is the status the instant a modal is answered while an
// action runs; the action's own Flash, OK, Notice or Fail replaces it.
const ackText = "working..."

// ack puts the answer's acknowledgment on the status line (lock held).
func (m *Model) ack() {
	m.status = ackText
	m.statusKind = "spin"
	m.statusAt = fx.Now()
}

// clearAck drops an acknowledgment nothing replaced: an action that
// ended without a word (a filter, a pick that only moved the view) must
// not leave a spinner turning.
func (m *Model) clearAck() {
	if m.statusKind == "spin" && m.status == ackText {
		m.status = ""
		m.statusKind = "info"
	}
}

func (m *Model) ok(msg string) {
	m.setStatus(msg)
	m.statusKind = "ok"
}

// next is what to do next ("press D on its row"): its own color, no
// shake (nothing went wrong), and a routine refresh's "refreshed at"
// doesn't replace it while it is up.
func (m *Model) next(msg string) {
	m.setStatus(msg)
	m.statusKind = "next"
}

// notice is a refusal: gold, with a shake, so it is seen. A
// cancellation ("approve canceled") is the answer you just gave, not a
// refusal: it is said plainly.
func (m *Model) notice(msg string) {
	m.setStatus(msg)
	if cancelRE.MatchString(msg) {
		return
	}
	m.statusKind = "warn"
	m.fx.Start("toast.shake", 0.3, nil)
}

// cancelRE is a plain cancellation: "canceled" or "<what> canceled",
// nothing after it. One with a reason ("approve canceled (destroy count
// not confirmed)") was refused, and is said as a refusal.
var cancelRE = regexp.MustCompile(`^([a-z][a-z -]* )?canceled$`)

func (m *Model) fail(msg string) {
	m.errText, m.errAt = msg, fx.Now()
	m.lastMsg = msg
	m.msgSeq++
	m.status = ""
	m.fx.Start("toast", 0.25, nil)
	m.fx.Start("toast.shake", 0.3, nil)
}

// aside says a message from a goroutine that outlives the action that
// started it (X's run follower) and reports whether it did. It never
// replaces the spinner of an action running (that action owns the line:
// the caller says it again later) and never names that action's row.
// kind is "ok", "warn", "fail" or "info".
func (m *Model) aside(kind, msg string) bool {
	switch {
	case m.action && m.status != "" && m.statusKind == "spin":
		return false // an action owns the line
	case m.errText != "":
		return false // an error is up until it is read: never wiped from aside
	case m.status != "" && fx.Now()-m.statusAt < fx.ToastSecs:
		return false // another message's toast is still being read
	}
	switch kind {
	case "ok":
		m.ok(msg)
	case "warn":
		m.notice(msg)
	case "fail":
		m.fail(msg)
	default:
		m.setStatus(msg)
	}
	m.statusRow = ""
	return true
}

// celebrate is confetti for a posted approval; a smaller burst for a
// comment or a review. Only ever after the post succeeded.
func (m *Model) celebrate(big bool) {
	count := 16
	secs := 1.1
	if big {
		count, secs = 46, 1.7
	}
	m.fx.Start("confetti", secs, map[string]any{"seed": seed(), "count": count, "big": big})
}

// launch is the release launch. Only ever after a release posted; any
// key ends it (and still does what it does).
func (m *Model) launch() {
	m.fx.Stop("confetti")
	m.fx.Start("launch", fx.LaunchSecs, map[string]any{"seed": seed()})
}

func seed() uint64 { return uint64(time.Now().UnixNano()) }

// localApproved: approved via A this session, for the PR's current head.
// Both heads must be known: an approval recorded without one, or a row
// whose head isn't loaded, stands for no head at all (GitHub's own
// review state, read each refresh, still counts).
func (m *Model) localApproved(pr *model.PR) bool {
	head, ok := m.approvedByMe[pr.Ident()]
	if !ok {
		return false
	}
	return head != "" && pr.HeadRefOid != "" && pr.HeadRefOid == head
}

func (m *Model) iApproved(pr *model.PR) bool {
	return m.localApproved(pr) || pr.MyApprovalStands(m.me)
}

// repoOf is the repo an item belongs to (its own, else the first).
func (m *Model) repoOf(item any) model.Repo {
	switch v := item.(type) {
	case *model.PR:
		if !v.Repo.IsZero() {
			return v.Repo
		}
	case *model.Issue:
		if !v.Repo.IsZero() {
			return v.Repo
		}
	}
	if len(m.repos) > 0 {
		return m.repos[0]
	}
	return model.Repo{}
}

// reposText is "owner/name", or "owner/a, b, c" for several in one org,
// or "owner/a, other/b" across orgs.
func (m *Model) reposText() string {
	out := m.reviewReposText()
	// with an organization read whole, counting the listed repos would
	// undersell it: name the organization instead
	if m.cfg != nil && len(m.cfg.Reviews.RequestedOrgs) > 0 {
		return out + " +requests in " + strings.Join(m.cfg.Reviews.RequestedOrgs, ", ")
	}
	if n := len(m.requested); n > 0 {
		out += fmt.Sprintf(" +%d requested", n)
	}
	return out
}

// reviewReposText is reposText for the review repos alone.
func (m *Model) reviewReposText() string {
	if len(m.repos) == 0 {
		return ""
	}
	if len(m.repos) == 1 {
		return m.repos[0].String()
	}
	same := true
	for _, r := range m.repos[1:] {
		if r.Owner != m.repos[0].Owner {
			same = false
		}
	}
	out := m.repos[0].String()
	for _, r := range m.repos[1:] {
		if same {
			out += ", " + r.Name
		} else {
			out += ", " + r.String()
		}
	}
	return out
}

// deployStuck is the release config's deploy_stuck_secs, or zero for
// the deploys package's default.
func deployStuck(cfg *config.Config) time.Duration {
	if cfg != nil && cfg.ReleasePR != nil && cfg.ReleasePR.DeployStuckSecs > 0 {
		return time.Duration(cfg.ReleasePR.DeployStuckSecs) * time.Second
	}
	return 0
}

// deployNoRunner is the release config's no_runner_after_secs (zero
// there is off); without a release config, the deploys package's default.
func deployNoRunner(cfg *config.Config) time.Duration {
	if cfg == nil || cfg.ReleasePR == nil {
		return deploys.NoRunnerAfter
	}
	return time.Duration(cfg.ReleasePR.NoRunnerAfterSecs) * time.Second
}

// botCheck is the [bots] test the deploy reads use to tell an
// environment automation approves; nil without a config.
func botCheck(cfg *config.Config) func(string) bool {
	if cfg == nil {
		return nil
	}
	return cfg.Bots.IsBot
}

// deployAutoGrace is the release config's deploy_auto_grace_secs: zero
// there means no grace (negative here), and no release config means the
// deploys package's default.
func deployAutoGrace(cfg *config.Config) time.Duration {
	if cfg == nil || cfg.ReleasePR == nil {
		return 0
	}
	return deploys.GraceOf(cfg.ReleasePR.DeployAutoGraceSecs)
}

// deployRefresh is how soon to look again while a deploy waits or runs:
// the release config's deploy_refresh_secs, else the default.
func (m *Model) deployRefresh() time.Duration {
	if m.cfg != nil && m.cfg.ReleasePR != nil {
		return deploys.RefreshInterval(m.cfg.ReleasePR.DeployRefreshSecs)
	}
	return deploys.RefreshEvery
}

// spansOwners reports whether the repos belong to more than one owner.
// orgsSpanOwners: a requested organization is not the first repo's
// owner, so two PRs of one name and number can come from two owners and
// every reference has to say which.
func orgsSpanOwners(repos []model.Repo, orgs []string) bool {
	for _, o := range orgs {
		if len(repos) == 0 || !strings.EqualFold(o, repos[0].Owner) {
			return len(repos) > 0
		}
	}
	return false
}

func spansOwners(repos []model.Repo) bool {
	for _, r := range repos[min(1, len(repos)):] {
		if !strings.EqualFold(r.Owner, repos[0].Owner) {
			return true
		}
	}
	return false
}

// namesRepo reports a repo the dashboard names beside a number (where's
// rule): any repo when several are configured, else one other than the
// reviewed repo.
func (m *Model) namesRepo(repo model.Repo) bool {
	return m.multi || m.multiOwner || len(m.repos) == 0 || repo != m.repos[0]
}

// foldRef is a workflow row's number as where would name it: num with
// the repo in front ("repo#N", "owner/repo#N", "repo:env") when the repo
// is named, else num alone.
func (m *Model) foldRef(repo model.Repo, num string) string {
	switch {
	case repo.Name == "" || !m.namesRepo(repo):
		return num
	case m.multiOwner:
		return workflow.Fold(repo.String(), num)
	}
	return workflow.Fold(repo.Name, num)
}

// where names a PR or issue for headings and status messages: "#N" when
// repo is the only review repo, "repo#N" when several are configured or
// the item comes from elsewhere (a release repo), and "owner/repo#N"
// when the configured repos span owners.
func (m *Model) where(repo model.Repo, n int) string {
	if m.multiOwner {
		return model.Ident{Repo: repo, Number: n}.String()
	}
	foreign := len(m.repos) == 0 || repo != m.repos[0]
	return model.Ref(repo, n, m.multi || foreign)
}
