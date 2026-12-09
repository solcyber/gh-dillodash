package workflow

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
)

// The membership answers of this session, per team and login: a team's
// members do not change under a running dashboard often enough to read
// them before every command, and a refused post costs a live release
// minutes. Errors are not remembered (a rate-limited read is an error,
// not "can't read the team"), and "not a member" is kept only for
// notMemberTTL, so a person added to the team mid-session needs no
// restart.
var (
	memberMu    sync.Mutex
	memberCache = map[string]memberAnswer{}
)

type memberAnswer struct {
	m  ghapi.TeamMembership
	at time.Time
}

// notMemberTTL is how long a "not a member" answer stands.
const notMemberTTL = 10 * time.Minute

// cachedMember is the session's answer for key, if it still stands.
func cachedMember(key string, now time.Time) (ghapi.TeamMembership, bool) {
	memberMu.Lock()
	defer memberMu.Unlock()
	a, ok := memberCache[key]
	if !ok {
		return ghapi.TeamMembership{}, false
	}
	if a.m.Readable && !a.m.Member && now.Sub(a.at) > notMemberTTL {
		delete(memberCache, key)
		return ghapi.TeamMembership{}, false
	}
	return a.m, true
}

func rememberMember(key string, m ghapi.TeamMembership, now time.Time) {
	memberMu.Lock()
	memberCache[key] = memberAnswer{m: m, at: now}
	memberMu.Unlock()
}

// ResetMembershipCache forgets the session's membership answers (tests).
func ResetMembershipCache() {
	memberMu.Lock()
	memberCache = map[string]memberAnswer{}
	memberMu.Unlock()
}

// PersonGuard is the identity check before a write that needs no
// approver, only a person: the steps below production (a promotion PR,
// its merge, a go or hold tag), which the branch rules leave open to
// anyone with write access. It refuses a bot login and nothing else, so
// [github] approvers_team never becomes a gate on those steps.
func PersonGuard(app App, what string) bool {
	me := app.Me()
	if cfg := app.Config(); cfg != nil && cfg.Bots.IsBot(me) {
		app.Notice(fmt.Sprintf("%s not made: %s is a bot login, and dillodash acts only as a person%s", what, me, tokenHint(app)))
		return false
	}
	return true
}

// PostGuard is the identity check before posting a command that a bot
// accepts only from an approver (what names the command, e.g.
// "/release-now"). It refuses (a gold notice, false) when the posting
// login is a bot login, or when [github] approvers_team is set and
// the login is not an active member of it: the bot would refuse the post
// anyway, and posting under the wrong identity costs a live release
// minutes. When the token cannot read the team, it warns and allows;
// with [github] approvers_team_strict it refuses instead.
// The refusal names the login and, when the token came from the
// environment, the variable to unset.
func PostGuard(app App, what string) bool {
	me := app.Me()
	cfg := app.Config()
	hint := tokenHint(app)
	if cfg != nil && cfg.Bots.IsBot(me) {
		app.Notice(fmt.Sprintf("%s not posted: %s is a bot login, and the bot accepts it only from an approver%s", what, me, hint))
		return false
	}
	if cfg == nil || cfg.GitHub.ApproversTeam == "" {
		return true
	}
	team := cfg.GitHub.ApproversTeam
	org, slug, _ := strings.Cut(team, "/")
	key := strings.ToLower(team + " " + me)
	m, ok := cachedMember(key, app.Now())
	if !ok {
		var err error
		m, err = app.GH().TeamMember(app.Context(), org, slug, me)
		if err != nil {
			if cfg.GitHub.ApproversTeamStrict {
				app.Notice(fmt.Sprintf("%s not posted: couldn't check %s is in @%s (%s), and approvers_team_strict refuses an unchecked post", what, me, team, err))
				return false
			}
			app.Notice(fmt.Sprintf("couldn't check %s is in @%s (%s) — posting %s anyway", me, team, err, what))
			return true
		}
		rememberMember(key, m, app.Now())
	}
	switch {
	case !m.Readable && cfg.GitHub.ApproversTeamStrict:
		app.Notice(fmt.Sprintf("%s not posted: this token can't read @%s (it needs the organization's Members read), and approvers_team_strict refuses an unchecked post", what, team))
		return false
	case !m.Readable:
		app.Notice(fmt.Sprintf("couldn't read @%s with this token (it needs the organization's Members read) — posting %s as %s unchecked", team, what, me))
		return true
	case !m.Member:
		app.Notice(fmt.Sprintf("%s not posted: %s is not in @%s, so the bot would refuse it%s", what, me, team, hint))
		return false
	}
	return true
}

// WarmMembership reads the approvers_team membership PostGuard needs
// in the background, so a guard that runs after a confirm finds it
// cached instead of reading it after the answer. A failed read is not
// remembered: PostGuard reads again and says why.
func WarmMembership(app App) {
	cfg := app.Config()
	if cfg == nil || cfg.GitHub.ApproversTeam == "" || cfg.Bots.IsBot(app.Me()) {
		return
	}
	team, me := cfg.GitHub.ApproversTeam, app.Me()
	key := strings.ToLower(team + " " + me)
	if _, ok := cachedMember(key, app.Now()); ok {
		return
	}
	org, slug, _ := strings.Cut(team, "/")
	gh, ctx, now := app.GH(), app.Context(), app.Now
	go func() {
		defer func() { _ = recover() }()
		if m, err := gh.TeamMember(ctx, org, slug, me); err == nil {
			rememberMember(key, m, now())
		}
	}()
}

// tokenHint names the environment variable the token came from, when it
// did: the usual way to post as the wrong login is a GH_TOKEN or
// GITHUB_TOKEN exported for something else in this shell.
func tokenHint(app App) string {
	src, ok := app.GH().(interface{ TokenSource() string })
	if !ok {
		return ""
	}
	s := src.TokenSource()
	if !ghapi.TokenFromEnv(s) {
		return "; gh auth switch (or GH_TOKEN=<your token>) to post as yourself"
	}
	return fmt.Sprintf("; the token comes from %s — unset it to post as gh's own login, or export your own token in it", s)
}

// WriteRefused says why a write to repo is refused, before any prompt:
// the repo is not in [github] allowed_repos. False means go on. The
// client refuses the write again underneath (ghapi.WithAllowedRepos);
// this only spares the person a confirm that cannot be sent.
func WriteRefused(app App, repo model.Repo, what string) bool {
	cfg := app.Config()
	if cfg == nil || cfg.GitHub.WriteAllowed(repo) {
		return false
	}
	app.Notice(fmt.Sprintf("%s refused: %s is not in [github] allowed_repos — this dashboard is read-only there", what, repo))
	return true
}

// HeadFresh is how old a head read may be when the answer comes and
// still stand for "just before the post"; an older one is read again.
var HeadFresh = 5 * time.Second

// headRead is one head read of a PR, in flight until done closes.
type headRead struct {
	done  chan struct{}
	start time.Time
	oid   string
	state string
	base  string
	err   error
}

var (
	headMu    sync.Mutex
	headReads = map[model.Ident]*headRead{}
)

// PrimeHead starts HeadStill's read now, on its own goroutine, so it
// runs while the confirm is on screen instead of after the answer: a
// caller primes right before its last question. The next HeadStill of
// the same PR takes it (once) when it began within HeadFresh. Prime only
// where the post is pinned to the head anyway (a review's commit_id): a
// push in the last seconds before the answer can slip past a primed
// read, so an unpinned command (/approve, release-now) reads after the
// answer.
func PrimeHead(app App, pr *model.PR) {
	if pr == nil || pr.HeadRefOid == "" {
		return
	}
	if p, ok := app.(interface{ PrimesHeads() bool }); ok && !p.PrimesHeads() {
		return // a scripted test app: HeadStill reads in line
	}
	r := readHead(app, pr)
	headMu.Lock()
	headReads[model.Ident{Repo: pr.Repo, Number: pr.Number}] = r
	headMu.Unlock()
}

// ForgetHead drops pr's primed read: its confirm was answered no, so it
// must not stand in for a later post's check (an unpinned one above all:
// release-now picked within HeadFresh of a canceled approve).
func ForgetHead(pr *model.PR) {
	if pr == nil {
		return
	}
	headMu.Lock()
	delete(headReads, model.Ident{Repo: pr.Repo, Number: pr.Number})
	headMu.Unlock()
}

// takeHead is the primed read of pr, if one began within HeadFresh, else
// a fresh read; either way the primed one is used up.
func takeHead(app App, pr *model.PR) *headRead {
	id := model.Ident{Repo: pr.Repo, Number: pr.Number}
	headMu.Lock()
	r, ok := headReads[id]
	delete(headReads, id)
	headMu.Unlock()
	if ok && app.Now().Sub(r.start) <= HeadFresh {
		return r
	}
	return readHead(app, pr)
}

func readHead(app App, pr *model.PR) *headRead {
	r := &headRead{done: make(chan struct{}), start: app.Now()}
	gh, ctx := app.GH(), app.Context()
	go func() {
		defer close(r.done)
		defer func() {
			if p := recover(); p != nil {
				r.err = fmt.Errorf("head read failed: %v", p)
			}
		}()
		r.oid, r.state, r.base, r.err = gh.PRHead(ctx, pr.Repo, pr.Number)
	}()
	return r
}

// HeadStill re-reads pr's head just before an approval posts and
// refuses (a gold notice, false) when it moved since the reviewer read
// it: the confirm can sit open while someone pushes, and an approval
// belongs to the code that was on screen. The review itself is pinned
// to the head shown (commit_id), so when the re-read fails it allows.
// A read primed (PrimeHead) within HeadFresh is used once; the read is
// the head alone (PRHead), not the whole detail.
func HeadStill(app App, pr *model.PR, what string) bool {
	if pr == nil || pr.HeadRefOid == "" {
		return true
	}
	r := takeHead(app, pr)
	<-r.done
	if r.err != nil || r.oid == "" {
		return true
	}
	if model.ShaMoved(pr.HeadRefOid, r.oid) {
		app.Notice(fmt.Sprintf("%s not posted: %s#%d moved from %s to %s since you read it — r reloads it, then look again",
			what, pr.Repo.Name, pr.Number, model.ShortSHA(pr.HeadRefOid), model.ShortSHA(r.oid)))
		app.Refresh(true)
		return false
	}
	return true
}

// HeadStillForCommand is HeadStill for a command that is not pinned to a
// commit (/release-now): the bot acts on whatever the head is when it
// reads the command, so the head is read after the answer (never a
// primed read), and a read that fails refuses instead of allowing — an
// unpinned command on an unchecked head could release code nobody
// reviewed. A PR that merged or closed meanwhile refuses too: the
// command would name a release that can no longer go.
func HeadStillForCommand(app App, pr *model.PR, what string) bool {
	if pr == nil {
		return true
	}
	ForgetHead(pr)
	if pr.HeadRefOid == "" {
		app.Notice(fmt.Sprintf("%s not posted: %s#%d's head isn't loaded — r reloads it, then try again", what, pr.Repo.Name, pr.Number))
		return false
	}
	r := readHead(app, pr)
	<-r.done
	if r.err != nil || r.oid == "" {
		why := "no head came back"
		if r.err != nil {
			why = r.err.Error()
		}
		app.Notice(fmt.Sprintf("%s not posted: couldn't re-read %s#%d's head (%s), and it isn't pinned to the commit you read — try again", what, pr.Repo.Name, pr.Number, why))
		return false
	}
	if model.ShaMoved(pr.HeadRefOid, r.oid) {
		app.Notice(fmt.Sprintf("%s not posted: %s#%d moved from %s to %s since you read it — r reloads it, then look again",
			what, pr.Repo.Name, pr.Number, model.ShortSHA(pr.HeadRefOid), model.ShortSHA(r.oid)))
		app.Refresh(true)
		return false
	}
	if r.state != "" && !strings.EqualFold(r.state, "OPEN") {
		app.Notice(fmt.Sprintf("%s not posted: %s#%d is %s now — r reloads it", what, pr.Repo.Name, pr.Number, strings.ToLower(r.state)))
		app.Refresh(true)
		return false
	}
	return true
}

// HeadCheck re-reads pr's head, state and base just before a post made
// with nothing primed (after the answer), and says why not to post, ""
// to go on. A review is pinned to its head but not its base, so a
// retarget since pr was read refuses either way. command marks a post
// pinned to nothing (an /approve): a read that fails, or brings no
// base, refuses it; a review whose read fails goes on, pinned to the
// head shown.
func HeadCheck(app App, pr *model.PR, command bool) string {
	if pr == nil {
		return ""
	}
	ForgetHead(pr)
	if pr.HeadRefOid == "" {
		if command {
			return "its head isn't loaded — r reloads it, then try again"
		}
		return ""
	}
	r := readHead(app, pr)
	<-r.done
	switch {
	case (r.err != nil || r.oid == "") && !command:
		return ""
	case r.err != nil:
		return fmt.Sprintf("couldn't re-read it (%s), and the command isn't pinned to the commit you read — try again", r.err)
	case r.oid == "":
		return "no head came back when it was read again — try again"
	case model.ShaMoved(pr.HeadRefOid, r.oid):
		return fmt.Sprintf("it moved from %s to %s since you read it — r reloads it, then look again", model.ShortSHA(pr.HeadRefOid), model.ShortSHA(r.oid))
	case r.state != "" && !strings.EqualFold(r.state, "OPEN"):
		return fmt.Sprintf("it is %s now — r reloads it", strings.ToLower(r.state))
	case r.base == "" && command:
		return "its base couldn't be read again, and the command isn't pinned to it — try again"
	case r.base != "" && pr.BaseRefName != "" && r.base != pr.BaseRefName:
		return fmt.Sprintf("retargeted from %s to %s since you read it — r reloads it, then m it again", pr.BaseRefName, r.base)
	}
	return ""
}

// postWindow is how far before a post's start a comment may be dated and
// still be that post, found by the re-read after an ambiguous failure:
// wide, because GitHub's clock and this one can differ by minutes (a
// laptop just out of sleep), and calling a landed command "NOT posted"
// invites the same command twice.
const postWindow = 10 * time.Minute

// Post posts body on repo#number as a comment and returns its id. It
// reads the thread's comment ids first; when the post then fails
// ambiguously (ghapi.Ambiguous: it may have landed), it re-reads the
// thread for a comment by this login with exactly body that was not
// there before, dated no earlier than postWindow before the post's
// start: found, the post counts as done (err nil). An identical older
// comment (a re-posted /approve after a failed apply) is never taken for
// the new one. unsure is true when the re-read failed, or when it found
// such a comment but the first read had failed (no telling old from
// new), so the caller says "may have posted" and refreshes instead of
// "NOT posted", which would invite a second post of the same command.
func Post(app App, repo model.Repo, number int, body string) (id int64, unsure bool, err error) {
	app.Flash(fmt.Sprintf("posting %s on %s#%d...", postWhat(body), repo.Name, number))
	before, berr := threadComments(app, repo, number)
	seen := make(map[int64]bool, len(before))
	for _, c := range before {
		seen[c.ID] = true
	}
	start := app.Now()
	id, err = app.GH().PostComment(app.Context(), repo, number, body)
	if err == nil || !ghapi.Ambiguous(err) {
		return id, false, err
	}
	comments, rerr := threadComments(app, repo, number)
	if rerr != nil {
		return 0, true, err
	}
	since := start.Add(-postWindow)
	want := strings.TrimSpace(body)
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if seen[c.ID] || !strings.EqualFold(c.Author.Login, app.Me()) || strings.TrimSpace(c.Body) != want || c.CreatedAt.Before(since) {
			continue
		}
		if berr != nil {
			return 0, true, err
		}
		return c.ID, false, nil
	}
	return 0, false, err
}

// threadComments is repo#number's comments: a PR's, or an issue's when
// the PR read fails (Post comments on both).
func threadComments(app App, repo model.Repo, number int) ([]model.Comment, error) {
	comments, err := app.GH().PRComments(app.Context(), repo, number)
	if err == nil {
		return comments, nil
	}
	is, ierr := app.GH().IssueDetail(app.Context(), repo, number)
	if ierr != nil {
		return nil, ierr
	}
	if is == nil {
		return nil, err
	}
	return is.Comments.Nodes, nil
}

// PostFailed is the status line for a failed Post of what: "NOT posted"
// when it surely did not land, "may have posted" (and a refresh, so the
// thread shows which) when the re-read could not tell.
func PostFailed(app App, lead, what string, unsure bool, err error) {
	if unsure {
		app.Fail(fmt.Sprintf("%s%s may have posted (%s) — refreshing; check the thread before posting it again", lead, what, err))
		app.Refresh(true)
		return
	}
	app.Fail(fmt.Sprintf("%s%s NOT posted: %s", lead, what, err))
}

// postWhat is a posted body's first word, for the status line while it
// goes out ("/approve", "release-now"), never the whole text.
func postWhat(body string) string {
	f := strings.Fields(body)
	if len(f) == 0 {
		return "a comment"
	}
	return text.Ellip(f[0], 40)
}
