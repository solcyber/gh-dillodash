// Package doctor is `gh dillodash config check`: it validates the config,
// finds the gh login and token, probes what the token can read in every
// repo, and says which workflows are on, all without starting the TUI.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/external"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow/failedruns"
	"github.com/solcyber/gh-dillodash/internal/workflow/releasepr"
	"github.com/solcyber/gh-dillodash/internal/workflow/waitingruns"
)

// Client is what the report needs of GitHub: the API plus where the
// token came from.
type Client interface {
	ghapi.Client
	Host() string
	TokenSource() string
}

// Run prints the build check, then builds the client from the gh login
// and prints the report; it returns an error when something is broken.
func Run(ctx context.Context, w io.Writer, cfg *config.Config, version string, build BuildCheck) error {
	fmt.Fprintf(w, "dillodash %s\n", version)
	if build != nil {
		st, installs := build(ctx)
		Build(w, st, installs)
		AutoUpdate(w, cfg.Update.Auto, os.Getenv(config.AutoUpdateVar))
	}
	fmt.Fprintf(w, "config: %s\n", cfg.Path)
	var src config.Source
	var pulled bool
	raw, rerr := os.ReadFile(cfg.Path)
	if rerr == nil {
		if src, pulled = config.ParseSource(raw); pulled {
			fmt.Fprintf(w, "  source: %s @ %s, pulled %s\n", src.Where(), model.ShortSHA(src.SHA), ago(src.At))
		}
	}
	for _, warn := range cfg.Warnings {
		fmt.Fprintf(w, "  warning: %s\n", warn)
	}
	d := cfg.Display
	subdued := "off (z or --subdued turns it on)"
	if d.Subdued {
		subdued = "on (z turns it off)"
	}
	fmt.Fprintf(w, "display: icons %s · theme %s · motion %s · subdued %s\n", d.Icons, d.Theme, d.Motion, subdued)
	if warn := external.PagerWarning(); warn != "" {
		fmt.Fprintf(w, "  warning: %s\n", warn)
	}
	// config init's example repo is not a repo anyone reviews: say so,
	// not that the token cannot see it; the sign-in is still checked, so
	// a new user learns both at once
	ph := config.Placeholders(raw, cfg.Reviews.Repos)
	fmt.Fprintf(w, "reviews: %s\n", joinRepos(cfg.Reviews.Repos))
	if len(ph) > 0 {
		fmt.Fprintf(w, "  FAILED: %s is the starter config's placeholder; put your own owner/name in [reviews] repos, then run config check again\n", strings.Join(ph, ", "))
	}
	if len(cfg.Reviews.Requested) > 0 {
		fmt.Fprintf(w, "requested: %s (only PRs that ask for your review, that you reviewed or opened)\n", joinRepos(cfg.Reviews.Requested))
	}
	if len(cfg.Reviews.RequestedOrgs) > 0 {
		fmt.Fprintf(w, "requested orgs: %s (the same PRs, in any repo of the organization)\n", strings.Join(cfg.Reviews.RequestedOrgs, ", "))
	}
	gh, err := newClient(ghapi.Options{Host: cfg.GitHub.Host, Version: version, Timeout: 15 * time.Second})
	if err != nil {
		fmt.Fprintf(w, "auth: FAILED: %s\n", err)
		return ErrSetup
	}
	if len(ph) > 0 {
		// the repos are not worth probing; the login is
		if me, err := signIn(ctx, w, gh); err == nil {
			fmt.Fprintf(w, "login: %s\n", me)
		}
		return ErrSetup
	}
	return Report(ctx, w, cfg, gh, src, pulled)
}

// newClient builds the client from the gh login; tests replace it, so a
// check never reaches GitHub from a test.
var newClient = func(o ghapi.Options) (Client, error) { return ghapi.New(o) }

// signIn prints the host and where the token came from, and reads the
// login: ErrSetup when it cannot.
func signIn(ctx context.Context, w io.Writer, gh Client) (string, error) {
	fmt.Fprintf(w, "host: %s\ntoken: from %s\n", gh.Host(), gh.TokenSource())
	if ghapi.TokenFromEnv(gh.TokenSource()) {
		fmt.Fprintf(w, "  note: %s in the environment overrides the gh login (gh auth status shows it); unset it to use gh's account\n", gh.TokenSource())
	}
	me, err := gh.Whoami(ctx)
	if err != nil {
		fmt.Fprintf(w, "login: FAILED: %s\n", err)
		return "", ErrSetup
	}
	return me, nil
}

// ErrFailed is what Run returns for anything the report printed as
// FAILED, so the caller prints one summary line, not the detail twice.
var ErrFailed = errors.New("config check failed (see above)")

// ErrSetup is ErrFailed (errors.Is says so) for what stops the check
// before it can look at anything: no sign-in, or the starter config's
// placeholder repo. The command exits 2 for it, as help says of usage,
// config and sign-in problems.
var ErrSetup error = setupError{}

type setupError struct{}

func (setupError) Error() string        { return ErrFailed.Error() }
func (setupError) Is(target error) bool { return target == ErrFailed }

// BotHint is the second half of the bot-login message: how to run as
// yourself, which depends on where the token came from.
func BotHint(source string) string {
	if ghapi.TokenFromEnv(source) {
		return "unset " + source + " to use gh's own login, or export your own token in it"
	}
	return "gh auth switch (or GH_TOKEN=<your token>) to run as yourself"
}

// approversLine reports the login's membership of [github]
// approvers_team: the bots accept release, window and plan commands only
// from its members, and dillodash refuses to post them otherwise.
func approversLine(ctx context.Context, w io.Writer, cfg *config.Config, gh Client, me string) {
	team := cfg.GitHub.ApproversTeam
	if team == "" {
		return
	}
	org, slug, _ := strings.Cut(team, "/")
	m, err := gh.TeamMember(ctx, org, slug, me)
	unchecked := "commands are posted unchecked"
	if cfg.GitHub.ApproversTeamStrict {
		unchecked = "approvers_team_strict refuses every such command until it can be read"
	}
	switch {
	case err != nil:
		fmt.Fprintf(w, "  approvers: couldn't check @%s: %s; %s\n", team, err, unchecked)
	case !m.Readable:
		fmt.Fprintf(w, "  approvers: couldn't read @%s with this token (it needs the organization's Members read); %s\n", team, unchecked)
	case !m.Member:
		fmt.Fprintf(w, "  approvers: %s is NOT in @%s; dillodash refuses to post /release-now, /release, /attend, /window-cancel and /approve as %s\n", me, team, me)
	default:
		fmt.Fprintf(w, "  approvers: %s is in @%s\n", me, team)
	}
}

// sourceLine says whether the pulled config is current, asking the host
// it was pulled from (the config's own host when the stamp names none,
// as a bare config pull does). The advice names --config when the file is
// not the one a bare pull writes.
func sourceLine(ctx context.Context, w io.Writer, gh Client, src config.Source, path string) {
	from := ghapi.Client(gh)
	repo := src.Repo.String()
	if src.Host != "" && !strings.EqualFold(src.Host, gh.Host()) {
		repo = src.Host + " " + repo
		c, err := newClient(ghapi.Options{Host: src.Host, Timeout: 15 * time.Second})
		if err != nil {
			fmt.Fprintf(w, "  source: couldn't check %s: %s\n", src.Where(), err)
			return
		}
		from = c
	}
	if _, sha, err := from.FileContents(ctx, src.Repo, src.Path, ""); err != nil {
		fmt.Fprintf(w, "  source: couldn't check %s: %s\n", src.Where(), err)
	} else if sha != src.SHA {
		cmd := "gh dillodash config pull"
		if path != "" && path != config.InstallPath(os.Getenv) {
			cmd += " --config " + path
		}
		fmt.Fprintf(w, "  source: OUTDATED — %s has a newer %s; run: %s\n", repo, src.Path, cmd)
	} else {
		fmt.Fprintln(w, "  source: current")
	}
}

// Report prints everything after the client exists: the token and the
// login, the source check, every repo's reach and the token's role in
// it, the budget and the workflows. Every review repo read-only fails
// the report: the dashboard would be watch-only in a way nobody chose.
// A login listed in [bots] fails the report: the dashboard would post
// reviews, comments and merges as the bot, and the audit trail of who
// approved is only meaningful when it is the human who decided.
func Report(ctx context.Context, w io.Writer, cfg *config.Config, gh Client, src config.Source, pulled bool) error {
	me, err := signIn(ctx, w, gh)
	if err != nil {
		return err
	}
	var botErr error
	if cfg.Bots.IsBot(me) {
		botErr = ErrFailed
		fmt.Fprintf(w, "login: FAILED: %s is a bot login ([bots] logins, or the [bot] suffix); reviews, comments and merges would be signed by it — %s\n", me, BotHint(gh.TokenSource()))
	} else {
		fmt.Fprintf(w, "login: %s", me)
		if cfg.GitHub.Login != "" && !strings.EqualFold(cfg.GitHub.Login, me) {
			fmt.Fprintf(w, "  (config expects %s: gh auth switch)", cfg.GitHub.Login)
		}
		fmt.Fprintln(w)
		approversLine(ctx, w, cfg, gh, me)
		if len(cfg.GitHub.AllowedRepos) > 0 {
			fmt.Fprintf(w, "  writes: only to %s (allowed_repos)\n", joinRepos(cfg.GitHub.AllowedRepos))
		}
	}
	if len(cfg.Reviews.MergeApplies) > 0 {
		fmt.Fprintf(w, "merges apply in: %s (merge_applies: M says so first)\n", joinRepos(cfg.Reviews.MergeApplies))
	}
	if a := cfg.Agent; a.HandoffLabel != "" || a.Login != "" {
		name := a.Name
		if name == "" {
			name = "the agent"
		}
		fmt.Fprintf(w, "agent: %s", name)
		if a.Login != "" {
			fmt.Fprintf(w, " (%s)", a.Login)
		}
		if a.HandoffLabel != "" {
			fmt.Fprintf(w, "; H adds %q", a.HandoffLabel)
		}
		if a.Section {
			fmt.Fprint(w, "; its section is on")
		}
		fmt.Fprintln(w)
	}
	if pulled {
		sourceLine(ctx, w, gh, src, cfg.Path)
	}
	failed := false
	listed, readOnly := 0, 0
	for _, repo := range cfg.Reviews.Repos {
		fmt.Fprintf(w, "repo %s:\n", repo)
		res, err := gh.ListOpen(ctx, []model.Repo{repo})
		if err != nil {
			fmt.Fprintf(w, "  list: FAILED: %s\n", err)
			failed = true
			continue
		}
		r := res[repo]
		if r.Err != nil {
			fmt.Fprintf(w, "  list: FAILED: %s\n", r.Err)
			failed = true
			continue
		}
		fmt.Fprintf(w, "  pull requests: %d open, issues: %d open\n", len(r.PRs), len(r.Issues))
		listed++
		switch {
		case r.Permission == "":
			fmt.Fprintln(w, "  write: not reported — fine-grained tokens report grants, not a role; a 403 names a missing one when it happens")
		case ghapi.CanWrite(r.Permission):
			fmt.Fprintf(w, "  write: yes (%s)\n", r.Permission)
		default:
			readOnly++
			fmt.Fprintf(w, "  write: NO (%s) — approve, comment, merge and deployment approval will 403\n", r.Permission)
		}
		for _, n := range r.Notes {
			fmt.Fprintf(w, "  note: %s\n", n)
		}
		if _, err := gh.WorkflowRuns(ctx, repo, "0000000000000000000000000000000000000000"); err != nil {
			fmt.Fprintf(w, "  actions: not readable (%s) — the CI column falls back to '?' when the check rollup is hidden too\n", verbose(err))
		} else {
			fmt.Fprintln(w, "  actions: readable")
		}
	}
	if len(cfg.Reviews.Requested) > 0 {
		res, err := gh.ListRequested(ctx, cfg.Reviews.Requested)
		if err != nil {
			fmt.Fprintf(w, "requested repos: FAILED: %s\n", err)
			failed = true
		} else {
			fmt.Fprintf(w, "requested repos: %d open PR(s) ask for your review, have your review, or are yours\n", len(res.PRs))
			for _, n := range res.Notes {
				fmt.Fprintf(w, "  note: %s\n", n)
			}
		}
	}
	if len(cfg.Reviews.RequestedOrgs) > 0 {
		res, err := gh.ListRequestedOrgs(ctx, cfg.Reviews.RequestedOrgs, cfg.Reviews.All())
		if err != nil {
			fmt.Fprintf(w, "requested orgs: FAILED: %s\n", err)
			failed = true
		} else {
			fmt.Fprintf(w, "requested orgs: %d more open PR(s), in repos not listed above, ask for your review, have your review, or are yours\n", len(res.PRs))
			for _, n := range res.Notes {
				fmt.Fprintf(w, "  note: %s\n", n)
			}
		}
	}
	if rate := gh.LastRate(); rate != nil && rate.Limit > 0 {
		fmt.Fprintf(w, "graphql budget: %d of %d points left (resets %s)\n", rate.Remaining, rate.Limit, rate.ResetAt.Local().Format("15:04"))
	}
	fmt.Fprintln(w, "workflows:")
	workflowsOn := 0
	on := func(name string, enabled bool, detail string) {
		state := "off"
		if enabled {
			state = "on"
			workflowsOn++
		}
		fmt.Fprintf(w, "  %-20s %s%s\n", name, state, detail)
	}
	on("terraform_approve", cfg.TerraformApprove != nil, "")
	if g := approveGates(cfg.TerraformApprove); g != "" {
		fmt.Fprintf(w, "    before A posts: %s\n", g)
	}
	if m := cfg.MaintenanceWindow; m != nil {
		on("maintenance_window", true, fmt.Sprintf("  manifests in %s, %s, window %s-%s", m.ManifestRepo, m.Timezone, m.Start, m.End))
	} else {
		on("maintenance_window", false, "")
	}
	if r := cfg.ReleasePR; r != nil {
		repos := "auto (ruleset " + r.Ruleset + " in " + r.Org + ")"
		if !r.Auto {
			repos = joinRepos(r.Repos)
		}
		on("release_pr", true, "  repos: "+repos+releaseReach(cfg))
		fmt.Fprintf(w, "    blocked before NOW: %s\n", releaseGates(r))
		manifestReach(ctx, w, cfg, gh)
	} else {
		on("release_pr", false, "")
	}
	if wr := cfg.WaitingRuns; wr != nil {
		poll := "with the refresh"
		if wr.PollSecs > 0 {
			poll = fmt.Sprintf("every %ds", wr.PollSecs)
		}
		repos := joinRepos(wr.Repos)
		if wr.Auto {
			repos = "auto (environments with required reviewers in " + strings.Join(wr.Orgs, ", ") + ")"
		}
		on("waiting_runs", true, "  repos: "+repos+"; read "+poll)
		waitingReach(ctx, w, wr, gh)
	} else {
		on("waiting_runs", false, "")
	}
	if pm := cfg.Promote; pm != nil {
		on("promote", true, fmt.Sprintf("  repos: %s; tiers %s → %s → %s; first-tier PRs listed: %s",
			joinRepos(pm.Repos), pm.First(), pm.Stage(), pm.Prod(), pm.FirstTierReviews))
	} else {
		on("promote", false, "")
	}
	if dp := cfg.Deployments; dp != nil {
		n := 0
		var repos []model.Repo
		for _, f := range dp.Follow {
			n += len(f.Environments)
			repos = append(repos, f.Repo)
		}
		on("deployments", true, fmt.Sprintf("  %s in %s; read every %ds; stale after %dh",
			text.Count(n, "environment"), joinRepos(repos), dp.EverySecs, dp.StaleAfterHours))
		deploymentsReach(ctx, w, dp, gh)
	} else {
		on("deployments", false, "")
	}
	if fr := cfg.FailedRuns; fr != nil {
		var repos []model.Repo // each once: two workflows in one repo name it once
		for _, f := range fr.Follow {
			if !slices.ContainsFunc(repos, func(r model.Repo) bool { return strings.EqualFold(r.String(), f.Repo.String()) }) {
				repos = append(repos, f.Repo)
			}
		}
		on("failed_runs", true, fmt.Sprintf("  %s in %s; read every %ds",
			text.Count(len(fr.Follow), "workflow"), joinRepos(repos), fr.EverySecs))
		failedRunsReach(ctx, w, fr, gh)
	} else {
		on("failed_runs", false, "")
	}
	if listed > 0 && readOnly == listed {
		failed = true
		fmt.Fprintln(w, "write: FAILED: every review repo is read-only to this token, so the dashboard could only watch — gh auth switch to an account with push, or ask for it")
	}
	fmt.Fprintln(w, "probed: the repository permission; not probed: fine-grained token grants (push without Pull requests: write still 403s on approve), Actions write for deployment approval, branch protection and rulesets — a 403 names the missing one when it happens")
	if botErr != nil || failed {
		return ErrFailed
	}
	fmt.Fprintf(w, "config check: OK (%s as %s, %s on)\n", text.Count(len(cfg.Reviews.Repos), "repo"), me, text.Count(workflowsOn, "workflow"))
	return nil
}

// approveGates is what terraform_approve checks before A posts, beside
// the plan (preflight_workflow, refuse_conflicting); "" when neither is
// set.
func approveGates(ta *config.TerraformApproveConfig) string {
	if ta == nil {
		return ""
	}
	var g []string
	if ta.PreflightWorkflow != "" {
		g = append(g, ta.PreflightWorkflow+" passed on the head (preflight_workflow)")
	}
	if ta.RefuseConflicting {
		g = append(g, "no conflict with the base (refuse_conflicting)")
	}
	return strings.Join(g, "; ")
}

// releaseGates is what reads a release blocked before NOW: its body's
// gate lines (required_line, blocked_line, unblocked_line) and a
// conflict with its base.
func releaseGates(r *config.ReleasePRConfig) string {
	var g []string
	if r.RequiredLine != nil {
		s := "no line matching required_line"
		if len(r.RequiredLineRepos) > 0 {
			s += " in " + joinRepos(r.RequiredLineRepos)
		}
		g = append(g, s+" (not on "+r.HotfixPrefix+" heads)")
	}
	if r.BlockedLine != nil {
		s := "a line matching blocked_line"
		if r.UnblockedLine != nil {
			s += " with none matching unblocked_line"
		}
		g = append(g, s)
	}
	return strings.Join(append(g, "a conflict with "+r.ProductionBranch), "; ")
}

// releaseReach is the release_pr line's tail: where /release-now is
// dispatched and whether a release in flight is followed live. Both go
// through the window's manifest repo.
func releaseReach(cfg *config.Config) string {
	r, m := cfg.ReleasePR, cfg.MaintenanceWindow
	if m == nil {
		return "; no dispatch or live progress without maintenance_window"
	}
	var s string
	switch {
	case r.ReleaseNowCommentOnly:
		s += fmt.Sprintf("; %s is posted only — the release repos' own workflow tells %s", r.ReleaseNowCommand, m.ManifestRepo)
	case r.ReleaseNowDispatch:
		s += fmt.Sprintf("; %s is dispatched to %s", r.ReleaseNowCommand, m.ManifestRepo)
	}
	if r.ApplyWorkflow != "" && r.ProgressPollSecs > 0 {
		s += fmt.Sprintf("; live progress every %ds from %s's %s", r.ProgressPollSecs, m.ManifestRepo, r.ApplyWorkflow)
	} else {
		s += "; live progress off"
	}
	switch {
	case r.SetApprove && r.ServerLane:
		s += fmt.Sprintf("; one A approves or releases the whole set (set_approve), and %s keeps the lane (server_lane)", m.ManifestRepo)
	case r.SetApprove:
		s += "; one A approves the whole set (set_approve; its NOW needs server_lane)"
	case r.ServerLane:
		s += fmt.Sprintf("; %s keeps the lane (server_lane)", m.ManifestRepo)
	}
	return s
}

// manifestReach probes what release_pr needs of the manifest repo: write
// to dispatch /release-now there, and its apply workflow's runs readable
// to follow a release. Neither fails the report: the release still goes
// through by hand (M) and its PR's labels and comments.
func manifestReach(ctx context.Context, w io.Writer, cfg *config.Config, gh Client) {
	r, m := cfg.ReleasePR, cfg.MaintenanceWindow
	live := r.ApplyWorkflow != "" && r.ProgressPollSecs > 0
	if m == nil || m.ManifestRepo.IsZero() || (!r.ReleaseNowDispatch && !live) {
		return
	}
	target := m.ManifestRepo
	if r.ReleaseNowCommentOnly {
		commentReach(ctx, w, cfg, gh)
	} else if r.ReleaseNowDispatch {
		res, err := gh.ListOpen(ctx, []model.Repo{target})
		if err == nil {
			err = res[target].Err
		}
		perm := res[target].Permission
		switch {
		case err != nil:
			fmt.Fprintf(w, "    dispatch to %s: not reachable (%s) — /release-now will need M to merge by hand\n", target, verbose(err))
		case perm == "":
			fmt.Fprintf(w, "    dispatch to %s: role not reported — a 403 names the missing grant when it happens\n", target)
		case ghapi.CanWrite(perm):
			fmt.Fprintf(w, "    dispatch to %s: yes (%s)\n", target, perm)
		default:
			fmt.Fprintf(w, "    dispatch to %s: NO (%s) — /release-now will need M to merge by hand\n", target, perm)
		}
	}
	if live {
		if _, err := gh.WorkflowFileRuns(ctx, target, r.ApplyWorkflow, "repository_dispatch", clock.Now()); err != nil {
			fmt.Fprintf(w, "    %s runs in %s: not readable (%s) — a release in flight is followed by its PR's labels and comments only\n", r.ApplyWorkflow, target, verbose(err))
		} else {
			fmt.Fprintf(w, "    %s runs in %s: readable\n", r.ApplyWorkflow, target)
		}
	}
}

// workflowDir is where a repo's Actions workflows live.
const workflowDir = ".github/workflows"

// commentReach probes comment mode (release_now_dispatch = "comment"):
// each release repo needs a workflow of its own, triggered by
// issue_comment, that tells the manifest repo about the command. It
// reports and never fails: without one, A fires the dispatch by hand
// once no run shows.
func commentReach(ctx context.Context, w io.Writer, cfg *config.Config, gh Client) {
	r := cfg.ReleasePR
	repos := r.Repos
	if r.Auto {
		cached, ok := releasepr.LoadCache(r.Cache, r.Org, 365*24*time.Hour, clock.Now())
		if !ok {
			fmt.Fprintf(w, "    comment workflows: not checked — the release repos are discovered by the dashboard and none are cached yet\n")
			return
		}
		repos = cached
	}
	word := strings.TrimPrefix(strings.TrimSpace(r.ReleaseNowCommand), "/")
	for _, repo := range repos {
		file, err := commentWorkflow(ctx, gh, repo, word)
		switch {
		case err != nil:
			fmt.Fprintf(w, "    comment workflow in %s: not readable (%s) — A fires the dispatch by hand when no run shows\n", repo, verbose(err))
		case file == "":
			fmt.Fprintf(w, "    comment workflow in %s: NONE (no workflow on issue_comment mentions %s) — A fires the dispatch by hand when no run shows\n", repo, word)
		default:
			fmt.Fprintf(w, "    comment workflow in %s: %s\n", repo, file)
		}
	}
}

// commentWorkflow is the first workflow file in repo that runs on
// issue_comment and mentions word, or "" when none does. A repo with no
// workflow directory has none.
func commentWorkflow(ctx context.Context, gh Client, repo model.Repo, word string) (string, error) {
	names, err := gh.DirFiles(ctx, repo, workflowDir)
	if err != nil {
		if e, ok := ghapi.AsError(err); ok && e.Status == 404 {
			return "", nil
		}
		return "", err
	}
	for _, name := range names {
		if !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml") {
			continue
		}
		data, _, err := gh.FileContents(ctx, repo, workflowDir+"/"+name, "")
		if err != nil {
			return "", err
		}
		body := string(data)
		if strings.Contains(body, "issue_comment") && (word == "" || strings.Contains(body, word)) {
			return name, nil
		}
	}
	return "", nil
}

func joinRepos(repos []model.Repo) string {
	parts := make([]string, len(repos))
	for i, r := range repos {
		parts[i] = r.String()
	}
	return strings.Join(parts, ", ")
}

// deploymentsReach reads each followed environment's newest deployment
// once and warns about one it cannot read (a repo the token cannot see,
// or without Deployments: Read), and about an environment with no
// deployment yet. It does not fail the check: the dashboard shows the
// row with the reason. Reporting only.
func deploymentsReach(ctx context.Context, w io.Writer, dp *config.DeploymentsConfig, gh ghapi.Client) {
	for _, f := range dp.Follow {
		for _, env := range f.Environments {
			deps, err := gh.Deployments(ctx, f.Repo, env)
			switch {
			case isNotFound(err):
				fmt.Fprintf(w, "    warning: %s %s: not found (%s) — check the repo's name, and that the token can see %s\n", f.Repo, env, verbose(err), f.Repo)
			case err != nil:
				fmt.Fprintf(w, "    warning: %s %s: not readable (%s) — the token needs Deployments: Read on %s\n", f.Repo, env, verbose(err), f.Repo)
			case len(deps) == 0:
				fmt.Fprintf(w, "    note: %s %s: no deployment yet (check the environment's name)\n", f.Repo, env)
			}
		}
	}
}

// failedRunsReach reads each followed workflow's runs and branches once:
// a workflow file that is not there yet, or a token that cannot read
// them, is a warning (never a failure; the workflow may not have landed).
func failedRunsReach(ctx context.Context, w io.Writer, fr *config.FailedRunsConfig, gh ghapi.Client) {
	for _, f := range fr.Follow {
		_, err := gh.WorkflowHeadRuns(ctx, f.Repo, f.Workflow, "", 1)
		switch {
		case isNotFound(err):
			fmt.Fprintf(w, "    warning: %s %s: no such workflow (%s) — check the file name, and that the token can see %s\n", f.Repo, f.Workflow, verbose(err), f.Repo)
		case err != nil:
			fmt.Fprintf(w, "    warning: %s %s: runs not readable (%s) — the token needs Actions: Read on %s\n", f.Repo, f.Workflow, verbose(err), f.Repo)
		}
		prefix := failedruns.GlobPrefix(f.BranchGlob)
		if _, err := gh.BranchRefs(ctx, f.Repo, prefix); err != nil && !isNotFound(err) {
			fmt.Fprintf(w, "    warning: %s branches under %q: not readable (%s) — the token needs Contents: Read on %s\n", f.Repo, prefix, verbose(err), f.Repo)
		}
	}
}

// verbose is the long form of a GitHub error (method and URL) for the
// report, where detail helps.
func verbose(err error) string {
	if e, ok := ghapi.AsError(err); ok {
		return e.Verbose()
	}
	return err.Error()
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "at an unknown time"
	}
	return clock.Ago(t, clock.Now())
}

// waitingReach reads which repos have an environment that needs a
// reviewer: with repos = "auto" the set it reads; with a list, the gated
// repos the list leaves out, whose waiting deploys never show (it warns,
// and does not fail the check). Reporting only.
func waitingReach(ctx context.Context, w io.Writer, wr *config.WaitingRunsConfig, gh ghapi.Client) {
	orgs := wr.Orgs
	if !wr.Auto {
		seen := map[string]bool{}
		for _, r := range wr.Repos {
			if o := strings.ToLower(r.Owner); !seen[o] {
				seen[o] = true
				orgs = append(orgs, r.Owner)
			}
		}
	}
	found, failed, err := waitingruns.Discover(ctx, gh, orgs)
	if err != nil {
		fmt.Fprintf(w, "    gated environments: not read (%s)\n", err)
		return
	}
	if failed > 0 {
		fmt.Fprintf(w, "    warning: the environments of %d repos could not be read (the token needs Environments: Read there)\n", failed)
	}
	if wr.Auto {
		fmt.Fprintf(w, "    discovered: %s\n", joinRepos(found))
		return
	}
	listed := map[string]bool{}
	for _, r := range wr.Repos {
		listed[strings.ToLower(r.String())] = true
	}
	var missing []model.Repo
	for _, r := range found {
		if !listed[strings.ToLower(r.String())] {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		verb, be, their := "has", "is", "its"
		if len(missing) > 1 {
			verb, be, their = "have", "are", "their"
		}
		fmt.Fprintf(w, "    warning: %s %s an environment that needs a reviewer but %s not listed: %s waiting deploys never show (repos = \"auto\" reads every such repo)\n",
			joinRepos(missing), verb, be, their)
	}
}

// isNotFound is a 404: a repo that does not exist, or one the token
// cannot see at all (GitHub answers 404 rather than 403 for those).
func isNotFound(err error) bool {
	e, ok := ghapi.AsError(err)
	return ok && e.Status == http.StatusNotFound
}
