// Package terraformapprove is the terraform plan-approval workflow: a plan
// bot posts a digest per stack ("### plan `env/stack`" with a Plan-id, a
// destroy count and a maintenance-window verdict), a plan-set trailer for
// multi-stack PRs, and ceremony digests; a reviewer approves by posting
// "/approve <id>" with the flags the validator demands
// (--confirm-destroys=N when the plan destroys, --outside-window="reason"
// to skip the maintenance window). The apply workflow reports its
// outcome on the thread and the apply gate status says when everything
// is applied.
//
// The digest and outcome shapes below are the documented protocol and
// stay package constants; the command, its flags and the bot login come
// from the config.
package terraformapprove

import (
	"regexp"
	"strings"
	"sync"

	"github.com/solcyber/gh-dillodash/internal/config"
)

// The plan bot's digest shapes.
var (
	// PlanStackRE finds the stack a digest is for: "### plan `env/stack`".
	PlanStackRE = regexp.MustCompile("###\\s*plan\\s+`([^`]+)`")
	// PlanNoticeRE is a "### plan `stack` — no changes" / "— skipped by
	// CI" / "— not CI-planned" notice, which supersedes an earlier digest
	// for the stack (an em dash, an en dash or plain hyphens).
	PlanNoticeRE = regexp.MustCompile("###\\s*plan\\s+`([^`]+)`\\s*[—–-]+\\s*(no changes|skipped by CI|not CI-planned)")
	// PlanRunRE is the Actions run a digest links.
	PlanRunRE = regexp.MustCompile(`/actions/runs/(\d+)`)
	// PlanIDRE is the "Plan-id: `<64 hex>`" line; hand-run digests bold
	// the label, so asterisks around the colon are tolerated.
	PlanIDRE = regexp.MustCompile("Plan-id\\**:\\**\\s*`([0-9a-f]{64})`")
	// PlanLivePathRE names a stack through its live-tree path: stacks are
	// always exactly <env>/<stack>.
	PlanLivePathRE = regexp.MustCompile(`terraform/live/([A-Za-z0-9._-]+/[A-Za-z0-9._-]+)`)
	// PlanDestroysRE is the validator's destroy-count parser's shape; the
	// LAST summary line in a comment counts.
	PlanDestroysRE = regexp.MustCompile(`Plan: (?:\d+ to import, )?\d+ to add, \d+ to change, (\d+) to destroy\.`)
	// PlanPairRE pairs an "<env>/<stack>" token with a `<64hex>` on the
	// same line (a combined multi-stack hand-run digest). Only used
	// against stacks that already carry a "skipped by CI" notice.
	PlanPairRE = regexp.MustCompile("([A-Za-z0-9._-]+/[A-Za-z0-9._-]+)[^\\n`]*`([0-9a-f]{64})`")
	// PlanSetMetaRE is the plan-set comment's machine-readable trailer:
	// <!-- plan-set: {"set_id", "head_sha", "members": [...], "skipped"} -->.
	PlanSetMetaRE = regexp.MustCompile(`(?s)<!--\s*plan-set:\s*(\{.*?\})\s*-->`)
	// HexIDRE is a plan, set or ceremony id.
	HexIDRE = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// The ceremony lane's shapes.
var (
	// CeremonyDigestRE is an approvable ceremony digest's exact head.
	CeremonyDigestRE = regexp.MustCompile("\\A### ceremony `(ceremonies/[^/`\\s]+\\.sh)`\\r?\\n\\r?\\n" +
		"Ceremony-id: `([0-9a-f]{64})`\\r?\\nHead: `([0-9a-f]{40})`\\r?\\n")
	// CeremonyFailedRE is a failed dry-run's digest (not approvable).
	CeremonyFailedRE = regexp.MustCompile("\\A### ceremony `(ceremonies/[^/`\\s]+\\.sh)`: dry-run FAILED")
	// CeremonyIDRE is the "Ceremony-id: `<64 hex>`" line.
	CeremonyIDRE = regexp.MustCompile("Ceremony-id: `([0-9a-f]{64})`")
	// CeremonyWindowRE is a ceremony digest's "Window: **disruptive**:" /
	// "Window: non-disruptive:" line.
	CeremonyWindowRE = regexp.MustCompile(`(?m)^Window: (?:\*\*)?([a-z-]+)(?:\*\*)?:`)
)

// What re-posting the same approve does after an outcome (Outcome.Retry).
const (
	// RetryResume: the cause was transient or fixed by hand; re-posting
	// the same approve resumes (or retries) it.
	RetryResume = "resume"
	// RetryRead: it depends on the cause the comment names; read it
	// before posting again.
	RetryRead = "read"
	// RetryReplan: the same plan is refused the same way; only a new
	// plan (a push, or the plan workflow re-run) moves it.
	RetryReplan = "re-plan"
	// RetryPaged: a human is paged; nothing is re-run until live state is
	// known.
	RetryPaged = "paged"
	// RetryNever: something is wrong that no approve fixes; it needs a
	// person to look (an issue).
	RetryNever = "never"
)

// Outcome is an apply report heading that is NOT a success, the label
// it reads as, the next step ({cmd} is the approve command) and what
// re-posting the same approve does.
type Outcome struct {
	Re    *regexp.Regexp
	Label string
	Next  string
	Retry string
}

// NextFor is the outcome's next step with the approve command filled in.
func NextFor(next, cmd string) string { return strings.ReplaceAll(next, "{cmd}", cmd) }

// The next steps the outcomes share.
const (
	nextResume      = "re-posting the same {cmd} resumes it"
	nextRailsDeny   = "if this PR changes a policy input, merge that change in a PR of its own, then re-plan this one; if main gained a rule since the plan, change the stack; re-posting the same {cmd} is denied the same way unless the PR body was the cause"
	nextRailsError  = "transient: once the cause the run log names is fixed (or later), re-posting the same {cmd} retries it"
	nextReadRefusal = "read the refusal; post {cmd} again only once its cause is fixed"
)

// ApplyOutcomes are the apply workflow's non-success headings, in
// priority order; the first that matches a comment wins.
var ApplyOutcomes = []Outcome{
	{regexp.MustCompile(`(?m)^## Window apply FAILED verification .*AUTO-REVERTED`),
		"apply AUTO-REVERTED in the window — re-plan before approving again",
		"fix the change and push for a new plan; never {cmd} the reverted plan again (it was applied once and is stale)", RetryReplan},
	{regexp.MustCompile(`(?m)^## Window apply FAILED verification .*NOT reverted`),
		"window apply FAILED verification, NOT reverted — a human is paged",
		"a human is paged: re-run nothing until live state is known", RetryPaged},
	// the rails found the plan binary destroying another count than its
	// digest said: no approve fixes that
	{regexp.MustCompile("(?ms)^(?:\\*\\*Apply refused: the policy rails on `?main`? deny|## Apply REFUSED — the policy rails on main).*the plan binary destroys \\d+"),
		"refused: the plan binary and its digest disagree on destroys",
		"don't {cmd} again: the plan binary and its digest disagree — open an issue", RetryNever},
	// the policy rails' report: the verdict line it carries tells a deny
	// from a rail that could not be evaluated (no verdict line: the step
	// failed before it reached one)
	{regexp.MustCompile(`(?ms)^## Apply REFUSED — the policy rails on main.*^Policy rails from main \([^)\n]*\): DENY\b`),
		"refused: the policy rails deny this plan", nextRailsDeny, RetryRead},
	{regexp.MustCompile(`(?m)^## Apply REFUSED — the policy rails on main`),
		"refused: the policy rails could not be evaluated", nextRailsError, RetryResume},
	{regexp.MustCompile("(?m)^\\*\\*Apply refused: the policy rails on `?main`? deny this plan"),
		"refused: the policy rails deny this plan", nextRailsDeny, RetryRead},
	{regexp.MustCompile("(?m)^\\*\\*Apply refused: the policy rails on `?main`? could not be evaluated"),
		"refused: the policy rails could not be evaluated", nextRailsError, RetryResume},
	{regexp.MustCompile("(?m)^\\*\\*Apply refused — `?[^`*\\n]+`? at the approved head is behind `?main`?"),
		"refused: the approved head is behind main",
		"update the branch from main, then re-plan; re-posting the same {cmd} is refused the same way", RetryReplan},
	{regexp.MustCompile(`(?m)^## Apply REFUSED — saved plan is stale`),
		"apply REFUSED: saved plan is stale — push to re-plan",
		"push or re-run the plan workflow, then {cmd} the new plan; re-posting this plan is refused the same way", RetryReplan},
	{regexp.MustCompile(`(?m)^## Apply FAILURE`),
		"apply FAILED — read the comment; re-post the same /approve to resume", nextResume, RetryResume},
	{regexp.MustCompile(`(?m)^## Apply (SKIPPED|CANCELLED)`),
		"apply did not run — read the comment; re-post the same /approve to resume", nextResume, RetryResume},
	{regexp.MustCompile(`(?m)^## Plan-set INCOMPLETE`),
		"plan-set INCOMPLETE — fix the cause, re-post the same /approve to resume", "fix the cause; then " + nextResume, RetryResume},
	{regexp.MustCompile(`(?m)^## Ceremony FAILED`),
		"ceremony FAILED — re-post the same /approve to re-run (idempotent)", "re-posting the same {cmd} re-runs it (idempotent)", RetryResume},
	{regexp.MustCompile(`(?m)^## Ceremony NOT RUN`),
		"ceremony NOT RUN — a gate refused; see the comment", "a gate refused it: " + nextReadRefusal, RetryRead},
}

var (
	// ApplyRefusedRE is what turns an approval down after it was
	// dispatched or queued: the apply workflow's "**Apply refused — ...**"
	// / "**Apply refused (maintenance window):**" / "**Apply refused:
	// ...**" (the policy rails' are outcomes of their own), its ceremony
	// re-validation "**Ceremony refused: ...**", window mode's "**Window
	// item refused before apply (P0):**" and the cutoff freeze's
	// "**Dropped from the maintenance-window queue (night of ...):**".
	// They name no id, so they attribute to the newest /approve before them.
	ApplyRefusedRE = regexp.MustCompile(`(?m)^\*\*(Apply refused[ (—:-]|Ceremony refused[ :]|Window item refused before apply|Dropped from the maintenance-window queue)`)
	// ApprovedIDRE is the "Approved: `<id>`" line an outcome report carries.
	ApprovedIDRE = regexp.MustCompile("Approved: `([0-9a-f]{64})`")
	// NotADigestRE marks the apply workflow's own reports, which carry
	// Plan-id lines but are never digests.
	NotADigestRE = regexp.MustCompile(`(?m)^(## (Apply |Window apply |Plan-set |Ceremony )|\*\*(Apply|Ceremony) refused|Auto-generated apply-log entry)`)
	// WindowVerdictRE is the "Window (...): **verdict**" line in a digest.
	WindowVerdictRE = regexp.MustCompile(`(?m)^Window \(([^)]*)\):\s*\*\*([^*\n]+)\*\*`)
	// UnclassifiedRE is the unbolded "Window (...): classification
	// unavailable ..." line a digest carries when the plan bot could not
	// classify the plan: no verdict, and the dispatcher classifies it
	// again (fail-safe: as disruptive and not revertible).
	UnclassifiedRE = regexp.MustCompile(`(?m)^Window \(([^)]*)\):\s*classification unavailable`)
	// NoWindowRE is the "Window: **n/a ...**" line of a repo that applies
	// on approval and has no maintenance window: nothing queues, so a
	// plain approve applies (the same as a digest with no Window line).
	NoWindowRE = regexp.MustCompile(`(?m)^Window:\s*\*\*\s*(n/a\b[^*\n]*)\*\*`)
)

// cmdRegexps are the config-shaped regexes, cached per command/flag set.
type cmdRegexps struct {
	cmd     *regexp.Regexp
	refused *regexp.Regexp
}

var (
	cmdMu    sync.Mutex
	cmdCache = map[[3]string]cmdRegexps{}
)

func cmdRes(cfg *config.TerraformApproveConfig) cmdRegexps {
	key := [3]string{cfg.ApproveCommand, cfg.ConfirmDestroysFlag, cfg.OutsideWindowFlag}
	cmdMu.Lock()
	defer cmdMu.Unlock()
	if r, ok := cmdCache[key]; ok {
		return r
	}
	r := cmdRegexps{
		// the validator's grammar, matched against the raw body: only a
		// comment it would accept counts as "/approve posted". It starts
		// with the command and a literal space, because the dispatcher
		// only fires on startsWith(body, "<command> ").
		cmd: regexp.MustCompile(`^` + regexp.QuoteMeta(cfg.ApproveCommand) + ` [ \t\r\n\f\v]*([0-9a-f]{64})` +
			`((?:[ \t]+(?:` + regexp.QuoteMeta(cfg.ConfirmDestroysFlag) + `=[0-9]+|` +
			regexp.QuoteMeta(cfg.OutsideWindowFlag) + `="[^"\r\n]*"))*)` +
			`[ \t\r\n\f\v]*$`),
		// the validator's replies when it turns a command down:
		// "**/approve refused:** ...", "not routed", "not dispatched"
		refused: regexp.MustCompile(`^\*\*` + regexp.QuoteMeta(cfg.ApproveCommand) + ` (refused|not routed|not dispatched):\*\*`),
	}
	cmdCache[key] = r
	return r
}

// CommandRE is the validator's grammar for the approve command built
// from the config: "^/approve <64 hex>( --confirm-destroys=N |
// --outside-window="...")*$". Group 1 is the id, group 2 the flags.
func CommandRE(cfg *config.TerraformApproveConfig) *regexp.Regexp { return cmdRes(cfg).cmd }

// RefusedRE matches the validator's "**/approve refused:**" (or "not
// routed" / "not dispatched") reply, built from the config's command.
func RefusedRE(cfg *config.TerraformApproveConfig) *regexp.Regexp { return cmdRes(cfg).refused }

// The window conductor's words on a PR it queued (from the digest bot or
// the window's conductor bot). None names a plan but the queue comment's
// marker; the rest attribute to the newest approve before them.
var (
	// WindowQueuedRE is "**Queued for the maintenance window: the night
	// of <date>, <time>**"; group 1 is the night when it says.
	WindowQueuedRE = regexp.MustCompile(`(?m)^\*\*Queued for the maintenance window(?:: the night of ([0-9]{4}-[0-9]{2}-[0-9]{2}))?`)
	// windowQueuedIDRE is the plan id in the queue comment's marker.
	windowQueuedIDRE = regexp.MustCompile(`"plan_id":\s*"([0-9a-f]{64})"`)
	// WindowScheduledRE is the freeze's "**Scheduled** for the
	// maintenance window tonight (<night>): ...".
	WindowScheduledRE = regexp.MustCompile(`(?m)^\*\*Scheduled\*\* for the maintenance window tonight(?: \(([^)\n]*)\))?`)
	// WindowNotScheduledRE is the freeze's "**Not scheduled tonight
	// (<night>): <flag>** — <reasons>. ..."; group 2 is the flag, group 3
	// the reasons.
	WindowNotScheduledRE = regexp.MustCompile(`(?m)^\*\*Not scheduled tonight(?: \(([^)\n]*)\))?: ([^*\n]+)\*\*(?:\s*[—–-]+\s*([^\n]*))?`)
	// WindowRolledRE is the run's "**Rolled:** <why>" at the item's turn.
	WindowRolledRE = regexp.MustCompile(`(?m)^\*\*Rolled:\*\*\s*([^\n]+)`)
	// WindowRemovedRE is "**Removed from the maintenance window** by
	// @<login>": the cancel command took it out; the approve no longer
	// stands.
	WindowRemovedRE = regexp.MustCompile(`(?m)^\*\*Removed from the maintenance window\*\* by @([A-Za-z0-9-]+(?:\[bot\])?)`)
)

// WindowState is what a window conductor comment says of the approve it
// follows: the card's label, and whether that approve no longer stands
// (removed from the window, or rolled because it no longer validated).
type WindowState struct {
	Label string
	Void  bool
	// PlanID is the plan the queue comment's marker names, "" otherwise.
	PlanID string
}

// ReadWindowComment reads a conductor comment; ok is false for any
// other comment.
func ReadWindowComment(body string) (WindowState, bool) {
	if m := WindowQueuedRE.FindStringSubmatch(body); m != nil {
		st := WindowState{Label: "queued for the window"}
		if m[1] != "" {
			st.Label += ", night of " + m[1]
		}
		if id := windowQueuedIDRE.FindStringSubmatch(body); id != nil {
			st.PlanID = id[1]
		}
		return st, true
	}
	if WindowScheduledRE.MatchString(body) {
		return WindowState{Label: "scheduled for tonight's window"}, true
	}
	if m := WindowNotScheduledRE.FindStringSubmatch(body); m != nil {
		label := "not scheduled tonight: " + strings.TrimSpace(strings.ReplaceAll(m[2], "`", ""))
		if why := firstClause(m[3], "; ", ". "); why != "" {
			label += " (" + why + ")"
		}
		return WindowState{Label: label}, true
	}
	if m := WindowRolledRE.FindStringSubmatch(body); m != nil {
		why := firstClause(m[1], " (", " — ", ". ")
		st := WindowState{Label: "rolled"}
		if why != "" {
			st.Label += ": " + why
		}
		// the slot re-validated the approval and it failed: it is gone
		st.Void = strings.Contains(m[1], "approval no longer validated")
		return st, true
	}
	if m := WindowRemovedRE.FindStringSubmatch(body); m != nil {
		return WindowState{Label: "removed from the window by @" + m[1], Void: true}, true
	}
	return WindowState{}, false
}

// firstClause is s up to the first of the cuts, without backticks or a
// trailing period, at most 80 characters.
func firstClause(s string, cuts ...string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "`", ""))
	for _, c := range cuts {
		if i := strings.Index(s, c); i >= 0 {
			s = s[:i]
		}
	}
	s = strings.TrimRight(strings.TrimSpace(s), ".")
	if r := []rune(s); len(r) > 80 {
		s = string(r[:79]) + "…"
	}
	return s
}
