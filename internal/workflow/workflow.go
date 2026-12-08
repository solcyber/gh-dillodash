// Package workflow defines how an optional workflow (a comment protocol a
// bot in your repos speaks) plugs into the dashboard. The core knows the
// generic pull request: a workflow can claim items for its own list
// sections, classify them with its own chips, add cards to the detail
// view, take over the approve key, gate merges and deployments, add keys
// of its own, highlight its markdown, and place things on the fortress
// map. Everything is optional: embed Base and override what you need.
package workflow

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/markdown"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
)

// Classification is a PR's chip as a workflow sees it.
type Classification struct {
	Label    string // chip text, e.g. "applied, needs review"
	Style    string // theme style name, e.g. "chip.await"
	NeedsYou bool   // counted in "N need you"; the title drawn gold
	Done     bool   // the title drawn dimmed (approved by me, draft)
}

// Row is one list row: a section header (Kind "header", Item a string)
// or an item of some kind ("pr", "issue", or a workflow's own kind).
type Row struct {
	Kind string
	Item any
	// Meta carries whatever the kind's renderer needs (a night for a
	// sub-header, a workflow state for a synthetic row).
	Meta map[string]any
}

// Ident identifies a row across refreshes.
func (r Row) Ident() model.Ident {
	switch v := r.Item.(type) {
	case *model.PR:
		return v.Ident()
	case *model.Issue:
		return v.Ident()
	case Identer:
		return v.Ident()
	}
	return model.Ident{}
}

// Identer is implemented by workflow items that are neither PRs nor issues.
type Identer interface{ Ident() model.Ident }

// Layout is a row kind's column widths for one frame, by column name.
type Layout map[string]int

// authorWKey is where the dashboard leaves the frame's shared author
// column width for the row kinds' layouts.
const authorWKey = "ui.author_w"

// SetAuthorW records the author column's width for this frame: the
// widest author of any row on screen, so every section's column is the
// same width.
func SetAuthorW(app App, w int) { app.SetState(authorWKey, w) }

// AuthorW is the author column's width for a kind whose own rows need
// own: the frame's shared width when one was recorded, never narrower
// than the kind's own.
func AuthorW(app App, own int) int {
	if n, ok := app.State(authorWKey).(int); ok && n > own {
		return n
	}
	return own
}

// RowKind renders rows of one kind.
type RowKind struct {
	Icon string // glyph name
	// Layout computes the column widths for the rows of this kind at
	// width w; numW is the "#number" column width shared by every kind.
	Layout func(app App, items []Row, w, numW, repoW int) Layout
	// Author names who a row is by (a PR's author, a run's actor), for
	// the author column's width, which every section shares; nil for a
	// kind whose item is a PR or an issue (read directly) or that has no
	// such column.
	Author func(row Row) string
	// Segs renders one row (after the gutter); pos is the row's place on
	// screen, which staggers ambient effects.
	Segs func(app App, row Row, L Layout, w, pos int) []text.Seg
	// URL is the row's web URL, or "".
	URL func(app App, row Row) string
	// Open handles Enter on the row; false lets the core open the item.
	Open func(app App, row Row) bool
	// Browse, when set, says the row has nothing to open in the dashboard
	// (a branch or a run, not a PR): the key bar offers o with this label
	// ("compare", "run") instead of Enter, and the hint line says o opens
	// it on GitHub. Enter, unless Open takes it (a deployment's and the
	// stage row's explain themselves), opens it on GitHub too; with no
	// browser on the host it shows the whole URL and copies nothing.
	Browse string
	// Title is the row's plain title (the core renders rows through Segs
	// and does not read it; a workflow may use it for its own rows).
	Title func(row Row) string
	// Live reports a row whose rendering changes between refreshes (a
	// release in flight): the dashboard keeps its frame clock running
	// for it instead of sleeping until the next refresh.
	Live func(app App, row Row) bool
	// Turn says whose move the row is (turn.go): the "your turn" section,
	// the summary, the offers, the hint line and the title all read it.
	// nil: the row has no move to make.
	Turn func(app App, row Row) Turn
	// NumText is what the rows print in the shared number column, when
	// that isn't the core's "repo#N" (a bare "#N" beside a repo column of
	// their own, or a label): the column is sized by it, so no room goes
	// to text the row never prints. nil means "repo#N".
	NumText func(row Row) string
}

// Key is a key binding a workflow adds.
type Key struct {
	View     string // "list" | "detail" | "issue" | "any"
	Ch       string // the key, e.g. "W", "M", "D": a key that acts is a capital
	Label    string // key-bar label
	Priority int    // key-bar order; lower is kept longer when narrow
	// Handler runs on the action goroutine: it may block on prompts and
	// GitHub calls.
	Handler func(app App)
	// Offer, when set, says whether the key acts on the focus and what it
	// would do there ("release NOW", "open the promotion PR"): the key
	// bar shows the chip only then, under that label, and the hint line
	// names it. nil: always offered, under Label.
	Offer func(f Focus) (label string, ok bool)
}

// Focus is what the key bar knows when it is drawn: the view, the
// selected list row or the open item, and the workflows' states. It is
// read while the dashboard holds its lock, so an Offer reads it and
// never calls back into the App.
type Focus struct {
	View   string // "list", "detail", "issue", ...
	Row    Row    // the selected list row (HasRow)
	HasRow bool
	Detail any       // the open *model.PR or *model.Issue (detail views)
	Listed *model.PR // the open PR's list row, when it has one
	Me     string
	Now    time.Time
	State  func(name string) any // a workflow's last state (App.State)
}

// Item is the focus's PR or issue: the selected row's in the list, the
// open one in a detail view.
func (f Focus) Item() any {
	if f.View == "list" {
		if f.HasRow {
			return f.Row.Item
		}
		return nil
	}
	return f.Detail
}

// ApproveOfferer is a workflow that takes over A on the focused PR and
// says what A will post there ("/approve plan-set", "release NOW"); ok
// false leaves A to the next workflow, then to a plain review.
type ApproveOfferer interface {
	ApproveOffer(f Focus) (label string, ok bool)
}

// ChipNoter is a workflow that adds a second chip beside a PR's chip on
// its row and its detail header ("preflight running"), never in place of
// it: the PR's own chip, and whether it needs you, stay as they are.
// listed is the PR's list row on the detail, nil on the list.
type ChipNoter interface {
	ChipNote(pr, listed *model.PR) (label, style string)
}

// InlinePattern is a markdown inline highlighter: a regexp matched
// against inline text, and the segments a match renders as.
type InlinePattern = markdown.InlinePattern

// Prompter is what an action may ask of the person: all three block the
// action goroutine until the dashboard has an answer.
type Prompter interface {
	// Confirm asks a y/N question.
	Confirm(question string) bool
	// Prompt reads a line; ok is false on Esc. Opts tune the prompt.
	Prompt(prompt string, opts PromptOpts) (string, bool)
	// Pick shows a menu; -1 on Esc.
	Pick(title string, labels []string) int
}

// PromptOpts tunes a line prompt.
type PromptOpts struct {
	Initial string
	// OnChange is called with the text as it is typed (a live filter).
	OnChange func(string)
	// MinLen, when > 0, draws the reason meter and refuses Enter below it;
	// Forbid lists characters the text may not contain.
	MinLen int
	Forbid string
	// Note is drawn under the prompt (what the reason is for).
	Note string
}

// TitleSegs is a Row.Meta key: a func(room int) []text.Seg the list
// draws in an issue row's title place, read at draw time (nil or too
// wide: the title).
const TitleSegs = "title.segs"

// App is what a workflow may call: the dashboard's services. The ui
// package implements it.
type App interface {
	Prompter
	// Status line.
	OK(msg string)
	Notice(msg string)
	// Next says what to press next ("press D on its row"): not a
	// refusal, so not gold and no shake.
	Next(msg string)
	Fail(msg string)
	Status(msg string)
	// Effects.
	Celebrate(big bool)
	Launch()
	Flash(msg string) // a message ahead of a blocking fetch
	// Data.
	GH() ghapi.Client
	Me() string
	Repos() []model.Repo
	MultiRepo() bool
	Config() *config.Config
	State(workflow string) any // the workflow's last applied state
	SetState(workflow string, s any)
	AllPRs() []*model.PR
	Issues() []*model.Issue
	LocalApproved(pr *model.PR) bool
	MarkApproved(pr *model.PR)
	// UnmarkApproved forgets a this-session approval (the review was
	// dismissed); the next refresh brings GitHub's word.
	UnmarkApproved(pr *model.PR)
	Detail() any // *model.PR or *model.Issue, or nil
	DetailListed() *model.PR
	Selected() (Row, bool)
	Rows() []Row
	Now() time.Time
	// Refresh asks for a background refresh; again=true queues one even
	// while one is in flight.
	Refresh(again bool)
	// RefreshSoon pulls the next refresh in to at most d from now.
	// It is for a step the viewer set off; something that moves on its
	// own is followed by a Poller, which reads only what it watches.
	RefreshSoon(d time.Duration)
	Width() int
	// Height is the screen's rows (a card leaves decoration out when
	// short of them).
	Height() int
	// Fx is the effect set, for row renderers (number pulses, glints).
	Fx() *fx.Fx
	// EditInEditor runs $EDITOR seeded with text; ok false on cancel.
	EditInEditor(seed string) (string, bool, error)
	// RunExternal runs argv on the terminal (a pager).
	RunExternal(argv []string) error
	// OpenDetail opens an item's detail view (on the action goroutine).
	OpenDetail(repo model.Repo, number int, kind string, listed any)
	// BumpDetail re-renders the detail view.
	BumpDetail()
	// CurrentView is "list" | "detail" | "files" | "patch" | "fortress".
	CurrentView() string
	Context() context.Context
	// StaleFor is what a release action (approve, merge, deploy,
	// window) says first on this build: the version it needs when this
	// build lacks its fix, else the gap when a newer release is out;
	// "" when the build is current (or not a release build).
	StaleFor(action string) string
	// RestartInto is the release installed in the background that this
	// session hasn't restarted into yet, else "".
	RestartInto() string
	// RestartAfterAction restarts into it (keeping the place) as soon
	// as the action in flight settles.
	RestartAfterAction()
}

// StaleGate runs ahead of a release action. With a newer release
// already installed it offers the restart first: yes restarts into it
// (keeping the place, so the key is one press away) and stops; no goes
// on with this build. On a stale build with nothing installed it shows
// StaleFor's line and asks whether to go on; false means stop, and the
// status line keeps the upgrade line.
func StaleGate(app App, action string) bool {
	if v := app.RestartInto(); v != "" {
		if app.Confirm(fmt.Sprintf("dillodash %s is installed — restart into %s first? (keeps your place)\nno goes on with this build", v, v)) {
			app.Notice(fmt.Sprintf("restarting into %s — press the key again once it is back", v))
			app.RestartAfterAction()
			return false
		}
		return true
	}
	s := app.StaleFor(action)
	if s == "" {
		return true
	}
	if app.Confirm(s + "\ngo on with this build anyway?") {
		return true
	}
	app.Notice(s)
	return false
}

// IApproved reports a review approval of pr by the viewer that still
// stands: one posted with a this session (for the current head), or
// the viewer's review on GitHub on the current head (an approval of an
// older commit is stale and does not count). The core's a refuses such a PR unless
// a workflow takes it first; a workflow that does must not submit a
// second review.
func IApproved(app App, pr *model.PR) bool {
	return app.LocalApproved(pr) || pr.MyApprovalStands(app.Me())
}

// Refresh results: a workflow computes State on the worker goroutine and
// hands it to Apply on the UI goroutine.
type State any

// QueuedProvider is implemented by a workflow state that holds items
// another workflow queued for the maintenance window (the release
// workflow's queued releases), so the window workflow can list them under
// their night without importing the release package.
type QueuedProvider interface {
	QueuedForWindow() []*model.PR
}

// ScheduledProvider is implemented by a workflow state that holds items
// already on a night's manifest (the scheduled label), so the window
// workflow keeps reading manifests for them after the freeze.
type ScheduledProvider interface {
	ScheduledForWindow() []*model.PR
}

// CIKey is the Ext key under which the core writes the CI cluster of a
// PR a workflow contributed through CIProvider.
const CIKey = "ci"

// CIProvider is implemented by a workflow state that lists PRs outside
// the review repos (the release workflow's releases) whose CI the core
// computes like every review PR's: the GraphQL rollup when the token can
// see it, else the Actions fallback, one cache and one call for all.
type CIProvider interface {
	CIPRs() []*model.PR
}

// DeployProvider is implemented by a workflow whose rows can carry
// deployments to approve (the release workflow's merged PRs, the waiting
// runs), so the list's key bar shows D while it is enabled.
type DeployProvider interface {
	ProvidesDeploys() bool
}

// RowDeployer is implemented by a workflow whose own list rows carry
// deployments D approves with no merged PR behind them (a waiting run).
// The core offers it the selected row before DeployTarget and the
// merged-PR path; handled false lets D go on. It runs on the action
// goroutine, so it may prompt and call GitHub.
type RowDeployer interface {
	DeployRow(app App, row Row) (handled bool)
}

// RunTarget is an Actions run the x key may act on (re-run, cancel,
// reject a deployment it waits on, read a job's log), and why it is on
// offer ("the release run", "waits on prod").
type RunTarget struct {
	Repo model.Repo
	Run  model.WorkflowRun
	Why  string
}

// RunProvider is implemented by a workflow whose selected row or open
// item carries Actions runs of its own (a release's run in another repo,
// a waiting run): x offers them ahead of the runs on the PR's own
// commit. It runs on the action goroutine and may read GitHub.
type RunProvider interface {
	RunTargets(app App) []RunTarget
}

// Poller is a workflow with items in flight that are cheaper to watch
// than a whole refresh is (a release moving through another repo's
// Actions run). Between refreshes, while Live says so, the dashboard
// runs Poll on its own goroutine every PollEvery and hands the patch to
// ApplyPoll on the UI goroutine. Poll reads its own state under its own
// lock and returns new values; it never touches the State the UI holds.
// err is only ever a rate limit, which pauses polling and refreshing
// alike; any other failure goes in the patch, for the poller's own card
// to show. A Poll with nothing to watch returns (nil, nil).
type Poller interface {
	PollEvery() time.Duration
	Live(app App) bool
	Poll(ctx context.Context, gh ghapi.Client) (patch any, err error)
	ApplyPoll(app App, patch any)
}

// Flusher is a workflow whose worker caches settled facts that a manual
// refresh (r) should read again: a run that a re-run reopened, say. Flush
// runs on the refresh goroutine, before that refresh's reads.
type Flusher interface {
	Flush()
}

// ManifestItem is what a window workflow's state tells another workflow
// about one manifest item (a release queued for the night), without
// importing it: the item's id, its status text as the conductor writes
// it, the night, the manifest's phase, the slot (RFC 3339) and whether
// the item is final. Issue is the manifest issue's number.
type ManifestItem struct {
	ID, Status, Flag, Night, Phase, StartUTC string
	Final                                    *bool
	Issue                                    int
	// HeadSHA is the head the freeze froze ("" = the manifest does not say).
	HeadSHA string
	// TSecs is the item's whole estimate and SettleSecs its verify
	// settle, in seconds (0 = the manifest does not say).
	TSecs, SettleSecs int
	// Lane and LaneOrder: the item's lane and its 1-based place among
	// the lane's scheduled items (0 = not said).
	Lane      string
	LaneOrder int
	// StartIsEstimate: StartUTC is an estimate, not a fixed slot; the
	// item starts as soon as the one ahead in its lane is final.
	StartIsEstimate bool
	// DispatchedUTC is when the conductor sent it ("" = not yet).
	DispatchedUTC string
	// Ahead is the id of the item ahead of it in its lane that is not
	// done yet ("" = none, or not known).
	Ahead string
}

// relItemRE is a release item's id: rel:<owner/>repo#N.
var relItemRE = regexp.MustCompile(`^rel:(?:[A-Za-z0-9_.-]+/)?([A-Za-z0-9_.-]+)#([0-9]+)$`)

// CancelID is the item id a cancel names for release repo#number (repo
// the short name): the manifest's own id when it is a rel: id of that
// same release, else rel:<repo>#<number>. The id comes from the
// manifest issue's body, so a malformed one (a second line, another
// release's id) is never spliced into a posted command.
func CancelID(id, repo string, number int) string {
	if m := relItemRE.FindStringSubmatch(id); m != nil && strings.EqualFold(m[1], repo) && m[2] == strconv.Itoa(number) {
		return id
	}
	return fmt.Sprintf("rel:%s#%d", repo, number)
}

// HeadMoved reports a frozen head that is not the current one. Either
// side empty can't be told (false); a short sha matches as a prefix.
func HeadMoved(frozen, head string) bool { return model.ShaMoved(frozen, head) }

// ManifestItemProvider is implemented by a window workflow's state: the
// manifest item of a release PR (repo short name and number), newest
// night first.
type ManifestItemProvider interface {
	ManifestItem(repo string, number int) (ManifestItem, bool)
}

// NightRow is the Meta key a window sub-header row carries its night
// (YYYY-MM-DD) under.
const NightRow = "night"

// Workflow is the hook set. Base provides no-op defaults.
type Workflow interface {
	Name() string
	Order() int

	// Worker goroutine. err is only ever a rate limit (ghapi.IsRateLimit)
	// that must back the whole refresh off; anything else a workflow
	// meets is a warning, and the state it returns alongside is what it
	// could still assemble.
	Refresh(ctx context.Context, gh ghapi.Client, repos []model.Repo, prs []*model.PR, issues []*model.Issue) (State, []string, error)
	Annotate(prs []*model.PR, issues []*model.Issue, s State)

	// UI goroutine, after a refresh lands.
	Apply(app App, s State)
	AfterApply(app App)

	// Classification.
	Claims(row Row) bool
	Classify(pr *model.PR, listed *model.PR, me string, localApproved bool) *Classification
	SearchText(row Row) string
	BotLogins() []string
	ChipStyles() map[string]string
	NeedsYou() []string

	// List.
	Sections(app App, terms []string, me string) []Row
	RowKinds() map[string]RowKind
	// HeaderExtra is a sub-header's countdown (kept on a narrow screen,
	// styled by how soon) and the rest it adds (clipped first).
	HeaderExtra(app App, row Row, w int) (countdown []text.Seg, segs []text.Seg)
	SummarySegs(app App) []text.Seg

	// Detail.
	EnrichDetail(ctx context.Context, gh ghapi.Client, pr *model.PR, listed *model.PR)
	DetailCards(app App, pr *model.PR, listed *model.PR, width int) []text.Line

	// Actions (action goroutine).
	Approve(app App, pr *model.PR, listed *model.PR) bool
	MergeBlock(pr *model.PR, me string) string
	MergeConfirm(app App, pr *model.PR) (ok bool, handled bool)
	DeployTarget(app App) *model.PR
	DeployComment(pr *model.PR, sha string) string
	Keys() []Key
	HelpRows() [][2]string
	LegendRows() [][]text.Seg

	// Markdown.
	InlinePatterns() []InlinePattern
	LineRenderer(line string, width int) []text.Line
	CodeLineSegs(line, lang string) []text.Seg

	// Fortress.
	FortressLaneLabel(repo model.Repo) string
}

// Base is an empty workflow to embed.
type Base struct{}

func (Base) Name() string { return "" }
func (Base) Order() int   { return 50 }
func (Base) Refresh(context.Context, ghapi.Client, []model.Repo, []*model.PR, []*model.Issue) (State, []string, error) {
	return nil, nil, nil
}
func (Base) Annotate([]*model.PR, []*model.Issue, State) {}
func (Base) Apply(App, State)                            {}
func (Base) AfterApply(App)                              {}
func (Base) Claims(Row) bool                             { return false }
func (Base) Classify(*model.PR, *model.PR, string, bool) *Classification {
	return nil
}
func (Base) SearchText(Row) string                                            { return "" }
func (Base) BotLogins() []string                                              { return nil }
func (Base) ChipStyles() map[string]string                                    { return nil }
func (Base) NeedsYou() []string                                               { return nil }
func (Base) Sections(App, []string, string) []Row                             { return nil }
func (Base) RowKinds() map[string]RowKind                                     { return nil }
func (Base) HeaderExtra(App, Row, int) ([]text.Seg, []text.Seg)               { return nil, nil }
func (Base) SummarySegs(App) []text.Seg                                       { return nil }
func (Base) EnrichDetail(context.Context, ghapi.Client, *model.PR, *model.PR) {}
func (Base) DetailCards(App, *model.PR, *model.PR, int) []text.Line           { return nil }
func (Base) Approve(App, *model.PR, *model.PR) bool                           { return false }
func (Base) MergeBlock(*model.PR, string) string                              { return "" }
func (Base) MergeConfirm(App, *model.PR) (bool, bool)                         { return false, false }
func (Base) DeployTarget(App) *model.PR                                       { return nil }
func (Base) DeployComment(*model.PR, string) string                           { return "" }
func (Base) Keys() []Key                                                      { return nil }
func (Base) HelpRows() [][2]string                                            { return nil }
func (Base) LegendRows() [][]text.Seg                                         { return nil }
func (Base) InlinePatterns() []InlinePattern                                  { return nil }
func (Base) LineRenderer(string, int) []text.Line                             { return nil }
func (Base) CodeLineSegs(string, string) []text.Seg                           { return nil }
func (Base) FortressLaneLabel(model.Repo) string                              { return "" }

// Context lets workflows find each other at construction (explicit
// cross-workflow dependencies: the window's clock, the plan parser).
type Context struct {
	Config *config.Config
	Repos  []model.Repo
	byName map[string]Workflow
}

// Get returns an enabled workflow by name, or nil.
func (c *Context) Get(name string) Workflow {
	if c == nil {
		return nil
	}
	return c.byName[name]
}

// Constructor builds a workflow from the config; nil means "not enabled".
type Constructor func(ctx *Context) (Workflow, error)

// Registry maps config table names to constructors. Workflow packages
// register themselves in init().
var Registry = map[string]Constructor{}

// Register adds a constructor.
func Register(name string, c Constructor) { Registry[name] = c }

// RunExpecter is a workflow that quickens when the viewer acts: an
// action (a merge, a dispatch, an approval) can set off runs that wait.
type RunExpecter interface {
	ExpectRuns(now time.Time)
}
