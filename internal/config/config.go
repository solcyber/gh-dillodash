// Package config reads dillodash's TOML config: which repos to review,
// how to draw the dashboard, which logins are bots, and the optional
// workflows (terraform approve, maintenance window, release PRs, waiting
// runs, promote). Auth is
// the gh CLI's business, so there is no token or user section.
//
// Load finds and parses a file; Parse is the pure core the tests drive.
// Problems come in two kinds: errors (a wrong type, an invalid choice, a
// missing required key) stop the load, while warnings (unknown keys with a
// "did you mean", a clamped refresh, a missing enabled = ...) are collected
// in Config.Warnings for the app to show. FindPath implements the search
// order.
package config

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// Config is a loaded, validated config. A nil workflow pointer means that
// workflow is off.
type Config struct {
	Path     string
	GitHub   GitHubConfig
	Reviews  ReviewsConfig
	Display  DisplayConfig
	Bots     BotsConfig
	Update   UpdateConfig
	Merge    MergeConfig // [merge]
	Agent    AgentConfig // [agent]
	Warnings []string

	TerraformApprove  *TerraformApproveConfig
	MaintenanceWindow *MaintenanceWindowConfig
	ReleasePR         *ReleasePRConfig
	WaitingRuns       *WaitingRunsConfig
	Promote           *PromoteConfig
	Deployments       *DeploymentsConfig
	FailedRuns        *FailedRunsConfig
	// Dispatches are the [[workflows.dispatch]] entries X may run; none
	// means X is off.
	Dispatches []DispatchConfig
}

// GitHubConfig is [github].
type GitHubConfig struct {
	Host  string // "github.com" or a GHES hostname
	Login string // expected login; "" = whoever gh is signed in as
	// ApproversTeam is "org/team": before posting a command a bot
	// validates by its author, dillodash checks the login is a member
	// ("" = no check beyond the bot rule)
	ApproversTeam string
	// ApproversTeamStrict refuses the command when the team's membership
	// cannot be read (a token without the organization's Members read,
	// or an error), instead of warning and posting unchecked.
	ApproversTeamStrict bool
	// BudgetGovernor slows the refresh and the polls as GitHub's budget
	// (REST or GraphQL, whichever is tighter) runs low for the hour, so
	// the dashboard never reaches the wall; actions are never held.
	BudgetGovernor bool
	// AllowedRepos, when set, are the only repos dillodash writes to:
	// every comment, review, merge, command, label, assignment, state
	// change, dispatch and run action on any other repo is refused, even
	// one opened with ':'. Empty = no restriction.
	AllowedRepos []model.Repo
}

// WriteAllowed reports whether dillodash may write to repo: always when
// allowed_repos is unset, else only to a listed repo (case-insensitive).
func (g GitHubConfig) WriteAllowed(repo model.Repo) bool {
	if len(g.AllowedRepos) == 0 {
		return true
	}
	for _, r := range g.AllowedRepos {
		if strings.EqualFold(r.String(), repo.String()) {
			return true
		}
	}
	return false
}

// AgentConfig is [agent]: the agent issues are handed to. An agent that
// cannot be @-mentioned (a GitHub App's bot) watches a label instead.
type AgentConfig struct {
	// HandoffLabel is the label H adds to hand the open item to the
	// agent ("" = H is off).
	HandoffLabel string
	// HandoffComment, when set, is posted with the label (the agent's
	// first instruction, a note for the humans watching).
	HandoffComment string
	// Name is what the dashboard calls the agent ("hand #6 to <name>?");
	// "" = "the agent".
	Name string
	// Login is the agent's GitHub login (an App's bot login, with or
	// without "[bot]"): its PRs, comments and reviews show Name, and are
	// the agent's, not a bot's noise.
	Login string
	// Section adds a list section, "with <name>": the open items carrying
	// HandoffLabel and the agent's own open PRs, moved there from the PR
	// and issue sections, so its queue is one place.
	Section bool
}

// IsAgent reports whether login is the agent's.
func (a AgentConfig) IsAgent(login string) bool {
	return a.Login != "" && IsLogin(login, strings.TrimSuffix(strings.ToLower(a.Login), "[bot]"))
}

// ReviewsConfig is [reviews].
type ReviewsConfig struct {
	Repos []model.Repo // >= 1, deduped, in config order
	// Requested are repos listed only for the open PRs whose review is
	// requested from me, that I reviewed, or that I opened (no issues):
	// a busy repo's review requests without the rest of its traffic.
	// Never one of Repos.
	Requested []model.Repo
	// RequestedOrgs are organizations read the same way as Requested,
	// whichever repo a PR is in: a repo that starts asking for a review
	// shows without being listed.
	RequestedOrgs []string
	CIRecheckSecs int
	// MergeApplies are repos where a merge deploys or applies (a pipeline
	// on push to the base): M says so in its question, and the detail's
	// header carries a chip.
	MergeApplies []model.Repo
}

// MergeApplies reports whether a merge in repo deploys or applies.
func (r ReviewsConfig) Applies(repo model.Repo) bool {
	for _, x := range r.MergeApplies {
		if strings.EqualFold(x.String(), repo.String()) {
			return true
		}
	}
	return false
}

// Multi reports whether more than one repo is listed (refs then carry
// the repo name).
func (r ReviewsConfig) Multi() bool {
	return len(r.Repos)+len(r.Requested) > 1 || len(r.RequestedOrgs) > 0
}

// All is Repos then Requested.
func (r ReviewsConfig) All() []model.Repo {
	return append(append([]model.Repo(nil), r.Repos...), r.Requested...)
}

// DisplayConfig is [display].
type DisplayConfig struct {
	RefreshSecs int    // >= MinRefreshSecs
	Icons       string // nerd | unicode | ascii
	Theme       string // auto | mono
	Motion      string // full | off
	Mascot      string // sprite | ascii | none
	// Subdued starts in subdued mode (z toggles it): motion off,
	// grayscale, spinners still, every time on screen to the minute.
	Subdued bool
	// Clock draws the header clock: UTC, then the same instant in
	// ClockTimezone (labeled ClockTZLabel, or the zone's abbreviation).
	Clock         bool
	ClockTimezone string // IANA zone, validated at parse
	ClockTZLabel  string // "" = derived (EST/EDT)
	// Room draws the dashboard as seen through a window from a room
	// while the release window is open (w steps out of it and back).
	Room bool
	// FortressEpigraph lays Borges's "On Exactitude in Science" over the
	// fortress map (b toggles it there).
	FortressEpigraph bool
	// Profile is a short badge drawn in the header ("" = none): which
	// config this dashboard runs, when one person runs more than one.
	Profile string
	// IdleAfterSecs is how long without a key before nobody is watching:
	// the refresh and the polls slow down, and catch up the moment a key
	// is pressed or the terminal is focused again. 0 turns the idle timer
	// off (a terminal that reports losing focus still slows it down).
	IdleAfterSecs int
	// Title sets the terminal's window title to what waits on you, so a
	// tab or a tmux window shows it while the dashboard is out of sight.
	Title bool
}

// ClockLocal is the header clock's second zone with its label (both
// validated at parse).
func (d DisplayConfig) ClockLocal() *clock.Local {
	l, _ := clock.NewLocal(d.ClockTimezone, d.ClockTZLabel)
	return l
}

// UpdateConfig is [update]: how dillodash keeps itself current.
type UpdateConfig struct {
	// Auto installs a newer release in the background (verified) and
	// offers a restart; false only warns, for a pinned host.
	Auto bool
	// Channel is which releases count: "stable" is the only one, the
	// published releases (never a draft or a prerelease).
	Channel string
}

// MinRefreshSecs is the floor for refresh_secs; lower values are clamped
// with a warning.
const MinRefreshSecs = 5

// MinIdleAfterSecs is the floor for idle_after_secs (other than 0): a
// pause to read a diff is not leaving.
const MinIdleAfterSecs = 60

// MinNoRunnerAfterSecs is the floor of release_pr.no_runner_after_secs:
// a job waits a little for a runner even when runners are healthy.
const MinNoRunnerAfterSecs = 60

// MinProgressPollSecs is the floor of release_pr.progress_poll_secs
// when it is on: each poll lists Actions runs and reads a run's jobs.
const MinProgressPollSecs = 10

// DefaultWaitingPollSecs and MinWaitingPollSecs are waiting_runs.poll_secs'
// default and floor: each poll lists one page of waiting runs per repo.
const (
	DefaultWaitingPollSecs = 30
	MinWaitingPollSecs     = 10
)

// BotsConfig is [bots].
type BotsConfig struct {
	Logins []string // lower-cased, deduped
}

// IsLogin reports whether login is the one bot account configured as bot
// (a digest_bot, a conductor_bot): the same login, or the GitHub App's
// "<bot>[bot]", case-insensitive. The match is exact, never a prefix:
// what a bot posts is trusted, so a configured "deploy" must not trust a
// person named "deploy-er". An empty bot matches nothing.
func IsLogin(login, bot string) bool {
	l := strings.ToLower(strings.TrimSpace(login))
	b := strings.ToLower(strings.TrimSpace(bot))
	if b == "" || l == "" {
		return false
	}
	return l == b || l == b+"[bot]"
}

// IsBot reports whether a login is a bot: it ends in "[bot]", or it
// equals a configured bot login, with or without that suffix
// (case-insensitive). The match is exact, not a prefix: a configured
// "al" must not make "alice" a bot.
func (b BotsConfig) IsBot(login string) bool {
	l := strings.ToLower(strings.TrimSpace(login))
	if l == "" {
		return false
	}
	if strings.HasSuffix(l, "[bot]") {
		return true
	}
	for _, bot := range b.Logins {
		if l == bot {
			return true
		}
	}
	return false
}

// CeremonyWindow is the terraform ceremony's nightly slot: a same-day
// wall-clock span in a zone.
type CeremonyWindow struct {
	Timezone string
	From, To clock.HM
}

// Local is the window's zone (the timezone was validated at parse time).
func (w *CeremonyWindow) Local() *clock.Local {
	l, _ := clock.NewLocal(w.Timezone, "")
	return l
}

// TerraformApproveConfig is [workflows.terraform_approve].
type TerraformApproveConfig struct {
	Repos                  []model.Repo // the review repos when unset
	DigestBot              string
	PlanWorkflow           string
	GateContext            string
	GateDonePrefixes       []string
	ApproveCommand         string
	ConfirmDestroysFlag    string
	OutsideWindowFlag      string
	OutsideWindowMinReason int
	CeremonyWindow         *CeremonyWindow // nil = no window restriction
	// PreflightWorkflow is the Actions workflow file ("preflight.yml")
	// whose run must succeed on the PR's head before the validator takes
	// an approve; "" = no such gate.
	PreflightWorkflow string
	// RefuseConflicting: the validator refuses an approve on a PR that
	// conflicts with its base, so A says so instead of posting.
	RefuseConflicting bool
}

// MaintenanceWindowConfig is [workflows.maintenance_window].
type MaintenanceWindowConfig struct {
	ManifestRepo   model.Repo // the first review repo when unset
	Timezone       string
	TZLabel        string // "" = derived (EST/EDT)
	Cutoff         clock.HM
	Start          clock.HM
	ReleaseFrom    clock.HM
	End            clock.HM
	QueuedLabel    string
	ScheduledLabel string
	RolledLabel    string
	AppliedLabel   string // the conductor's label on a verified release
	FailedLabel    string // and on a failed one
	PendingLabel   string // and on one merged whose deploy waits on an environment approval
	// RevertedLabel is the label on a release that failed verification
	// and was reverted at the runtime.
	RevertedLabel  string
	ManifestLabel  string
	ManifestTitle  string // contains {night}
	ConductorBot   string
	Team           string // "org/team", hints only
	AttendCommand  string
	ReleaseCommand string
	CancelCommand  string

	// The night's later rules, as the conductor runs them.
	//
	// MissedFreezeMarker is the text a conductor comment carries when the
	// run found the manifest still open (the freeze never ran): nothing
	// fires that night. MissedFreezeGraceMins is how long after the
	// cutoff an open manifest counts as a missed freeze without that
	// comment (0 = only the comment). MissedFreezeHint is the recovery
	// the night shows ("" = a generic one).
	MissedFreezeMarker    string
	MissedFreezeGraceMins int
	// AttendedDays are the weekdays whose nights someone is expected to
	// attend. Empty: every night, and the night asks for the attend
	// command whenever a held item needs someone. Set: only those nights
	// ask; another night says it is not an attended one. The conductor
	// still takes the commands on any night.
	AttendedDays     []time.Weekday
	MissedFreezeHint string
	// LateSkip is when the run stops starting new items; Closer is when
	// the conductor closes the night. Both are wall clock in the window's
	// zone, nil = not set (not shown).
	LateSkip *clock.HM
	Closer   *clock.HM

	// Reserved is reserved_from / reserved_to / reserved_stacks: the
	// span the apply dispatcher refuses an immediate apply to a reserved
	// stack without the outside-window flag (nil = none).
	Reserved *ReservedWindow
}

// MissedHint is the recovery hint of a missed freeze.
func (m *MaintenanceWindowConfig) MissedHint() string {
	if strings.TrimSpace(m.MissedFreezeHint) != "" {
		return strings.TrimSpace(m.MissedFreezeHint)
	}
	return "nothing runs on this night; whoever runs the conductor can start it by hand"
}

// Local is the window's zone with its label (both validated at parse).
func (m *MaintenanceWindowConfig) Local() *clock.Local {
	l, _ := clock.NewLocal(m.Timezone, m.TZLabel)
	return l
}

// Title renders manifest_title for a night ("2026-10-21"): {night} is
// the night, {hhmm} the window's start.
func (m *MaintenanceWindowConfig) Title(night string) string {
	return strings.NewReplacer(nightPlaceholder, night, hhmmPlaceholder, m.Start.String()).Replace(m.ManifestTitle)
}

// MatchNight reads the night (YYYY-MM-DD) out of a manifest issue title
// shaped like manifest_title; ok is false when the title does not match.
func (m *MaintenanceWindowConfig) MatchNight(title string) (string, bool) {
	re := nightRE(m.ManifestTitle)
	if re == nil {
		return "", false
	}
	sub := re.FindStringSubmatch(strings.TrimSpace(title))
	if sub == nil {
		return "", false
	}
	return sub[1], true
}

const (
	nightPlaceholder = "{night}"
	hhmmPlaceholder  = "{hhmm}"
)

// wallRE is a wall clock written into a title ("22:00").
var wallRE = regexp.MustCompile(`\b\d{2}:\d{2}\b`)

// titlePart quotes a literal part of manifest_title for the match: a
// {hhmm} placeholder, and any wall clock written literally, match any
// HH:MM. A conductor that titles its manifests with the start time
// keeps matching across a change of that time (a manifest opened under
// the old title is still read).
func titlePart(s string) string {
	var b strings.Builder
	for i, lit := range strings.Split(s, hhmmPlaceholder) {
		if i > 0 {
			b.WriteString(`\d{2}:\d{2}`)
		}
		last := 0
		for _, loc := range wallRE.FindAllStringIndex(lit, -1) {
			b.WriteString(regexp.QuoteMeta(lit[last:loc[0]]))
			b.WriteString(`\d{2}:\d{2}`)
			last = loc[1]
		}
		b.WriteString(regexp.QuoteMeta(lit[last:]))
	}
	return b.String()
}

func nightRE(pattern string) *regexp.Regexp {
	pre, post, ok := strings.Cut(pattern, nightPlaceholder)
	if !ok {
		return nil
	}
	// a second {night} in the suffix is matched literally; one capture is enough
	return regexp.MustCompile(`^` + titlePart(strings.TrimSpace(pre)) + `\s*(\d{4}-\d{2}-\d{2})\s*` + titlePart(strings.TrimSpace(post)) + `$`)
}

// ReleasePRConfig is [workflows.release_pr].
type ReleasePRConfig struct {
	Auto                    bool         // repos = "auto": discover by ruleset
	Repos                   []model.Repo // explicit list when !Auto
	Org                     string
	Ruleset                 string
	DiscoverTTLSecs         int
	Cache                   string // expanded: ~ and {org} resolved
	ProductionBranch        string
	StagingBranch           string
	ReleasePrefix           string
	HotfixPrefix            string
	GoTagPrefix             string
	HoldTagPrefix           string
	ListOtherPRs            bool
	ReleaseNowCommand       string
	ReleaseNowMinReason     int
	ReleaseNowDispatch      bool   // the manifest repo is told of a posted command (true, or "comment"): refire and the M gate are on
	ReleaseNowCommentOnly   bool   // "comment": the app repo's own workflow fires the dispatch; dillodash posts the command only
	ReleaseNowDispatchEvent string // its event_type
	ApplyWorkflow           string // the manifest repo's workflow file whose dispatch runs carry a release ("" = don't look)
	ApplyRunMatch           string // the run title substring naming a release; placeholders {repo} {number}
	ProgressPollSecs        int    // how often a release in flight is polled (0 = no live progress)
	ProgressTimeoutSecs     int    // give up following a release after this long
	ApprovalQueuesForWindow bool
	MergeMethod             string // merge | squash | rebase
	MergedKeepSecs          int
	DeployStuckSecs         int
	// NoRunnerAfterSecs is how long a deploy's job may sit queued with no
	// runner before its row names the runner it waits for (0 = off).
	NoRunnerAfterSecs int
	// DeployAutoGraceSecs is how long an environment that a [bots] login
	// reviews may wait before it is put to the viewer to approve.
	DeployAutoGraceSecs   int
	DeployRefreshSecs     int
	DeployApprovalComment string // placeholders {repo} {number} {sha}
	// LeaseLabel is the label of the issue (in the manifest repo) whose
	// machine block says who is running which repo's release; "" = off.
	LeaseLabel string
	// LaneOrder is the release repos' order on a manual night (short
	// names): after one is released, the next one's open release is
	// offered; empty = no order
	LaneOrder []string
	// ApplyBudgetMins is how long a release in flight is expected to
	// take, for the countdown on its row (0 = no countdown)
	ApplyBudgetMins int
	// SetApprove: with two or more releases ready, A offers the whole
	// set (every review, and for NOW every command) in one confirm.
	SetApprove bool
	// ServerLane: the manifest repo releases posted commands one at a
	// time in lane order (a release lane), so A never waits for the
	// release ahead, and a release it holds shows as held.
	ServerLane bool
	// LaneQueuedLabel and LaneHeldLabel are the release lane's labels on
	// a release PR: waiting its turn, and held because a release ahead
	// of it did not verify.
	LaneQueuedLabel string
	LaneHeldLabel   string
	// BlockedLine marks a release that the release job will refuse: a
	// line of its body that matches (a gate the release tooling wrote as
	// BLOCKED) and no line matching UnblockedLine (a waiver). nil = off.
	BlockedLine   *regexp.Regexp
	UnblockedLine *regexp.Regexp
	// RequiredLine marks a release whose body has no matching line (no
	// gate line at all) as one the release job will refuse. nil = off.
	// It never applies to a hotfix (a head under HotfixPrefix), and with
	// RequiredLineRepos set only to releases in those repos. With several
	// gate lines, the last one is the verdict BlockedLine reads.
	RequiredLine      *regexp.Regexp
	RequiredLineRepos []model.Repo // empty = every release repo
}

// DeployComment renders deploy_approval_comment for a merged release.
func (r *ReleasePRConfig) DeployComment(repo model.Repo, number int, sha string) string {
	rep := strings.NewReplacer("{repo}", repo.String(), "{number}", strconv.Itoa(number), "{sha}", sha)
	return rep.Replace(r.DeployApprovalComment)
}

// WaitingRunsConfig is [workflows.waiting_runs].
type WaitingRunsConfig struct {
	// Auto (repos = "auto", the default): read every repo in Orgs with an
	// environment that has required reviewers, found by reading the
	// environments and kept DiscoverTTLSecs; a repo that gains a gated
	// environment is read without a config edit. Off: exactly Repos.
	Auto            bool
	Orgs            []string     // auto: the organizations; unset = requested_orgs, else the review repos' owners
	DiscoverTTLSecs int          // auto: how long a discovery is kept
	Cache           string       // auto: the discovery cache file (expanded; {org} = the orgs joined by "+")
	Repos           []model.Repo // the explicit list (Auto off)
	ApprovalComment string       // placeholders {repo} {workflow} {run}
	// PollSecs is how often the waiting runs are read between refreshes
	// (0 = only with the refresh; else >= MinWaitingPollSecs). A run that
	// waits on an environment is usually approved within minutes, so the
	// refresh cadence alone can miss it.
	PollSecs int
}

// Comment renders approval_comment for a run: the repo as owner/name,
// the workflow's name and the run id.
func (w *WaitingRunsConfig) Comment(repo model.Repo, workflow string, run int64) string {
	rep := strings.NewReplacer("{repo}", repo.String(), "{workflow}", workflow, "{run}", strconv.FormatInt(run, 10))
	return rep.Replace(w.ApprovalComment)
}

// DeploymentsConfig is [workflows.deployments]: environments whose newest
// deployment the dashboard follows for as long as it is the newest, days
// if need be, and flags once its newest status is StaleAfterHours old.
type DeploymentsConfig struct {
	// EverySecs is how often the deployments are read (>=
	// MinDeploymentsEverySecs): two calls per followed environment.
	EverySecs int
	// StaleAfterHours flags a deployment whose newest status (or the
	// deployment itself, with no status) is older than this.
	StaleAfterHours int
	// Follow is the [[workflows.deployments.follow]] entries, in order.
	Follow []DeploymentFollow
}

// DeploymentFollow is one [[workflows.deployments.follow]] entry: a repo
// and the environments in it to follow.
type DeploymentFollow struct {
	Repo         model.Repo
	Environments []string
}

// DefaultDeploymentsEverySecs, MinDeploymentsEverySecs and
// DefaultStaleAfterHours are [workflows.deployments]' defaults and floor.
const (
	DefaultDeploymentsEverySecs = 900
	MinDeploymentsEverySecs     = 60
	DefaultStaleAfterHours      = 48
)

// DefaultDeployments is [workflows.deployments] with every default and
// nothing to follow.
func DefaultDeployments() *DeploymentsConfig {
	return &DeploymentsConfig{EverySecs: DefaultDeploymentsEverySecs, StaleAfterHours: DefaultStaleAfterHours}
}

// FailedRunsConfig is [workflows.failed_runs]: Actions workflows whose
// failed runs on matching branches stay on the dashboard for as long as
// the branch they belong to exists.
type FailedRunsConfig struct {
	// EverySecs is how often the runs are read (>= MinFailedRunsEverySecs):
	// two calls per follow entry (its runs, the branches its glob names).
	EverySecs int
	// Follow is the [[workflows.failed_runs.follow]] entries, in order.
	Follow []FailedRunsFollow
}

// FailedRunsFollow is one [[workflows.failed_runs.follow]] entry: a
// workflow file in a repo and the branches whose failed runs to show.
type FailedRunsFollow struct {
	Repo model.Repo
	// Workflow is the workflow file's name ("lander.yml").
	Workflow string
	// BranchGlob is a path.Match pattern ("lane/*") a run's branch must
	// match: the run's own branch, else a word of its title (a run started
	// by a dispatch runs on the default branch and names its branch in
	// its run-name). A pattern with no metacharacter ("main") is one
	// branch: only its own runs are read.
	BranchGlob string
	// LookbackHours bounds the runs read: those created in the last this
	// many hours.
	LookbackHours int
}

// DefaultFailedRunsEverySecs, MinFailedRunsEverySecs and
// DefaultFailedRunsLookbackHours are [workflows.failed_runs]' defaults
// and floor.
const (
	DefaultFailedRunsEverySecs     = 300
	MinFailedRunsEverySecs         = 60
	DefaultFailedRunsLookbackHours = 48
)

// DefaultFailedRuns is [workflows.failed_runs] with every default and
// nothing to follow.
func DefaultFailedRuns() *FailedRunsConfig {
	return &FailedRunsConfig{EverySecs: DefaultFailedRunsEverySecs}
}

// DefaultWaitingRuns is [workflows.waiting_runs] with every default but
// discovery: a config file that names no repos discovers them (Auto),
// one built in code lists its own (Repos).
func DefaultWaitingRuns() *WaitingRunsConfig {
	return &WaitingRunsConfig{DiscoverTTLSecs: 21600, Cache: DefaultWaitingCache, ApprovalComment: "dillodash: approved {workflow} run {run} in {repo}", PollSecs: DefaultWaitingPollSecs}
}

// Default is a Config with every default and no repos. Workflows are off
// (nil); their defaults are DefaultTerraformApprove, DefaultMaintenanceWindow,
// DefaultReleasePR and DefaultWaitingRuns.
func Default() *Config {
	return &Config{
		GitHub:  GitHubConfig{BudgetGovernor: true}, // Host "": $GH_HOST, then gh's default host, then github.com
		Reviews: ReviewsConfig{CIRecheckSecs: 900},
		Display: DisplayConfig{RefreshSecs: 300, Icons: "nerd", Theme: "auto", Motion: "full", Mascot: "sprite", Clock: true, ClockTimezone: "America/New_York", Room: true, FortressEpigraph: true, IdleAfterSecs: 300, Title: true},
		Bots:    BotsConfig{Logins: []string{"github-actions", "dependabot"}},
		Update:  UpdateConfig{Auto: true, Channel: "stable"},
	}
}

// DefaultTerraformApprove is [workflows.terraform_approve] with every
// default; Repos stays nil (= the review repos).
func DefaultTerraformApprove() *TerraformApproveConfig {
	return &TerraformApproveConfig{
		DigestBot:              "github-actions",
		PlanWorkflow:           "plan.yml",
		GateContext:            "terraform/apply-gate",
		GateDonePrefixes:       []string{"applied:", "ceremony executed:"},
		ApproveCommand:         "/approve",
		ConfirmDestroysFlag:    "--confirm-destroys",
		OutsideWindowFlag:      "--outside-window",
		OutsideWindowMinReason: 20,
	}
}

// DefaultMaintenanceWindow is [workflows.maintenance_window] with every
// default; ManifestRepo stays zero (= the first review repo).
func DefaultMaintenanceWindow() *MaintenanceWindowConfig {
	// an example window, not anyone's real one: set yours in the config
	return &MaintenanceWindowConfig{
		Timezone:       "UTC",
		Cutoff:         clock.HM{H: 12, M: 0},
		Start:          clock.HM{H: 16, M: 0},
		ReleaseFrom:    clock.HM{H: 15, M: 55},
		End:            clock.HM{H: 17, M: 0},
		QueuedLabel:    "window:queued",
		ScheduledLabel: "window:scheduled",
		RolledLabel:    "window:rolled",
		AppliedLabel:   "window:applied",
		FailedLabel:    "window:failed",
		PendingLabel:   "window:pending",
		RevertedLabel:  "window:reverted",
		ManifestLabel:  "window-manifest",
		ManifestTitle:  "Window {night}",
		ConductorBot:   "github-actions",
		AttendCommand:  "/attend",
		ReleaseCommand: "/release",
		CancelCommand:  "/window-cancel",

		MissedFreezeMarker:    "MISSED FREEZE",
		MissedFreezeGraceMins: 30,
	}
}

// DefaultWaitingCache is the waiting runs discovery cache's default,
// before ~, $XDG_CACHE_HOME and {org} are resolved.
const DefaultWaitingCache = "~/.cache/dillodash/waiting-repos-{org}.json"

// DefaultReleaseCache is the cache default before ~, $XDG_CACHE_HOME and
// {org} are resolved.
const DefaultReleaseCache = "~/.cache/dillodash/release-repos-{org}.json"

// DefaultReleasePR is [workflows.release_pr] with every default; Org stays
// "" (= the owner shared by the review repos) and Cache unexpanded.
func DefaultReleasePR() *ReleasePRConfig {
	return &ReleasePRConfig{
		Auto:                    true,
		Ruleset:                 "release",
		DiscoverTTLSecs:         86400,
		Cache:                   DefaultReleaseCache,
		ProductionBranch:        "main",
		StagingBranch:           "stage",
		ReleasePrefix:           "release/",
		HotfixPrefix:            "hotfix/",
		GoTagPrefix:             "go/",
		HoldTagPrefix:           "hold/",
		ListOtherPRs:            true,
		ReleaseNowCommand:       "/release-now",
		ReleaseNowMinReason:     20,
		ReleaseNowDispatch:      true,
		ReleaseNowDispatchEvent: "release-now",
		ApplyWorkflow:           "apply.yml",
		ApplyRunMatch:           "rel:{repo}#{number}",
		ProgressPollSecs:        30,
		ProgressTimeoutSecs:     5400,
		MergeMethod:             "merge",
		MergedKeepSecs:          43200,
		DeployStuckSecs:         2700,
		NoRunnerAfterSecs:       600,
		DeployAutoGraceSecs:     300,
		LaneQueuedLabel:         "release:now-queued",
		LaneHeldLabel:           "release:held",
		DeployRefreshSecs:       30,
		DeployApprovalComment:   "dillodash: release {repo}#{number} merged as {sha}",
	}
}

// Overrides are the command-line flags that beat the file.
type Overrides struct {
	Repos       []string // --repo (repeatable): replaces [reviews] repos
	RefreshSecs *int     // --refresh
	Icons       string   // --icons
	Theme       string   // --theme
	Motion      string   // --motion
	Mono        bool     // --mono: theme = "mono"
	Subdued     bool     // --subdued: subdued = true
}

// Error is one config problem: "<path>: [section] key: why". Path and
// Where may be empty, in which case they are left out.
type Error struct {
	Path  string
	Where string // "[section] key", "[section]" or a flag like "--repo"
	Why   string
}

func (e *Error) Error() string {
	parts := make([]string, 0, 3)
	for _, p := range []string{e.Path, e.Where, e.Why} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ": ")
}

// Attended reports the night of day is one someone is expected to
// attend: any night when AttendedDays is empty.
func (c *MaintenanceWindowConfig) Attended(day time.Weekday) bool {
	if len(c.AttendedDays) == 0 {
		return true
	}
	for _, d := range c.AttendedDays {
		if d == day {
			return true
		}
	}
	return false
}

// NextAttended is the first attended weekday after day (day itself
// when it is the only one).
func (c *MaintenanceWindowConfig) NextAttended(day time.Weekday) time.Weekday {
	for i := 1; i <= 7; i++ {
		if d := time.Weekday((int(day) + i) % 7); c.Attended(d) {
			return d
		}
	}
	return day
}
