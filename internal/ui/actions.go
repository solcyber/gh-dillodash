package ui

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/external"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// Actions run on the action goroutine with a lockedApp; anything that
// touches model state goes through app or an explicit lock. The fields
// read bare here (gh, wf, cfg, ctx, me, multi, repos) never change after
// New.

// mergeable are the GitHub mergeStateStatus values a merge may try
// (UNKNOWN: GitHub has not computed it yet; the merge call itself still
// refuses a blocked PR).
var mergeable = map[string]bool{"CLEAN": true, "HAS_HOOKS": true, "UNSTABLE": true, "UNKNOWN": true, "": true}

// reviewOwed: GitHub says a review stands between this PR and a merge.
// An empty reviewDecision is a branch that asks for no approving review
// (a ruleset with 0 approvals), where the merge state decides.
func reviewOwed(pr *model.PR) bool {
	return pr.ReviewDecision != "" && pr.ReviewDecision != "APPROVED"
}

// blockedWhy says what a blocked PR waits for, from its base branch's
// rules (read now: this runs on the action goroutine), or def when the
// rules can't be read or name nothing.
func (m *Model) blockedWhy(pr *model.PR, def string) string {
	if pr.BaseRefName == "" {
		return def
	}
	rules, err := m.gh.BranchRules(m.ctx, m.repoOf(pr), pr.BaseRefName)
	if err != nil {
		return def
	}
	if why := model.BlockedWhy(pr, rules); why != "" {
		return why
	}
	return def
}

// canMergeUnreviewed: GitHub has said a PR with no review decision can
// merge. An unknown or missing merge state is not that.
func canMergeUnreviewed(pr *model.PR) bool {
	switch strings.ToUpper(pr.MergeStateStatus) {
	case "CLEAN", "HAS_HOOKS", "UNSTABLE":
		return true
	}
	return false
}

// changesRequestedBy names a reviewer whose standing review asks for
// changes, or "".
func changesRequestedBy(pr *model.PR) string {
	for _, r := range pr.Opinions.Nodes {
		if r.State == "CHANGES_REQUESTED" {
			return text.OrQ(r.Author.Login)
		}
	}
	return ""
}

// unreviewed: no review is asked for and no approval is on the PR.
func unreviewed(pr *model.PR) bool {
	if pr.ReviewDecision != "" {
		return false
	}
	for _, r := range pr.Opinions.Nodes {
		if r.State == "APPROVED" {
			return false
		}
	}
	return true
}

// showDetail switches to the detail view (lock held).
func (m *Model) showDetail(detail any, kind string, started float64, listed *model.PR) {
	if m.status != "" && m.statusKind == "spin" {
		m.status = ""
	}
	m.detailKind = kind
	m.detail = detail
	m.detailPartial = false // openItem marks a partial one after
	m.detailHeld = false
	m.detailListed = listed
	m.detailLoadedAt = started
	m.detailVer++
	m.view = ViewDetail
	m.sawDetail()
	m.scroll = 0
	m.searchQ = ""
	m.raw = false             // rendered markdown, whatever the last PR was shown as
	delete(m.glide, "detail") // a fresh page starts at the top, no glide from the old offset
	m.errText = ""
}

// doApprove is the 'a' key: a workflow may take it over; otherwise a
// plain GitHub review approval after a confirmation.
func (m *Model) doApprove(app *lockedApp) {
	d := app.Detail()
	pr, ok := d.(*model.PR)
	if !ok {
		if i, ok := d.(*model.Issue); ok {
			app.Notice(fmt.Sprintf("%s is an issue — nothing to approve; C comments, T tags someone", m.where(m.repoOf(i), i.Number)))
		}
		return
	}
	where := m.where(m.repoOf(pr), pr.Number)
	if m.writeRefused(app, m.repoOf(pr), "approving "+where) {
		return
	}
	state := pr.State
	if state == "" {
		state = "OPEN"
	}
	if state != "OPEN" {
		// merged/closed while you were reading: a review is meaningless
		app.Notice(fmt.Sprintf("%s is %s — nothing to approve", where, strings.ToLower(state)))
		return
	}
	if pr.IsDraft {
		app.Notice(fmt.Sprintf("%s is a draft — GitHub refuses reviews on drafts", where))
		return
	}
	if strings.EqualFold(pr.Author.Login, m.me) {
		app.Notice(fmt.Sprintf("you authored %s — a self-approval counts for nothing", where))
		return
	}
	if !workflow.StaleGate(app, "approve") {
		return
	}
	if label, _, _, _ := m.decision(pr, app.DetailListed()); label == model.LabelNoReview {
		// nothing asks a review of it: an approval changes nothing, and
		// the habit of giving one is what this question breaks (a PR a
		// workflow labels or takes over never gets here: decision asks
		// the workflows first)
		if !app.Confirm(fmt.Sprintf("%s needs no review — nothing on its branch asks for one, and GitHub merges it on its checks. Approve anyway?", where)) {
			app.Notice(fmt.Sprintf("approve canceled — %s needs no review", where))
			return
		}
	}
	// A workflow goes first even on a PR you approved: its command (a
	// release-now, an /approve --outside-window) is not a second review.
	if m.wf.Approve(app, pr, app.DetailListed()) {
		return
	}
	if m.wf.ReleaseShaped(pr) || m.wf.ReleaseShaped(app.DetailListed()) {
		// a release never gets a plain review from here: its workflow
		// could not place it (its state is not loaded), so say that
		app.Notice(fmt.Sprintf("couldn't read release state for %s — press r and retry", where))
		return
	}
	if app.IApproved(pr) {
		app.Notice(fmt.Sprintf("%s is already approved by you for this head — a second review changes nothing", where))
		return
	}
	workflow.PrimeHead(app, pr) // the head check runs while the question is read
	if !app.Confirm(fmt.Sprintf("submit a GitHub review approval of %s as %s?", where, m.me)) {
		workflow.ForgetHead(pr)
		app.Notice("approve canceled")
		return
	}
	app.Flash(fmt.Sprintf("approving %s as %s...", where, m.me))
	if !workflow.HeadStill(app, pr, "approval") {
		return
	}
	if err := m.gh.Approve(m.ctx, m.repoOf(pr), pr.Number, "", pr.HeadRefOid); err != nil {
		app.Fail(fmt.Sprintf("review approval of %s failed: %s%s", where, err, deploys.TokenHint(err, "Pull requests", m.repoOf(pr))))
		return
	}
	app.MarkApproved(pr)
	app.OK(fmt.Sprintf("review-approved %s as %s", where, m.me))
	app.Celebrate(false)
	app.ReloadDetail()
	app.Refresh(true)
}

// doComment posts a comment on the open item: inline (c) or in $EDITOR
// (C), optionally seeded with a mention (t).
func (m *Model) doComment(app *lockedApp, useEditor bool, seed string) {
	d := app.Detail()
	var repo model.Repo
	var number int
	switch v := d.(type) {
	case *model.PR:
		repo, number = m.repoOf(v), v.Number
	case *model.Issue:
		repo, number = m.repoOf(v), v.Number
	default:
		return
	}
	where := m.where(repo, number)
	if m.writeRefused(app, repo, "commenting on "+where) {
		return
	}
	var body string
	if !useEditor && seed == "" {
		// one line here; Enter on an empty line opens $EDITOR for more
		t, ok := app.Prompt(fmt.Sprintf("comment on %s as %s (Enter posts; Enter on an empty line opens $EDITOR; Esc cancels):", where, m.me), workflow.PromptOpts{})
		if !ok {
			app.Notice("comment canceled")
			return
		}
		if strings.TrimSpace(t) == "" {
			useEditor = true
		}
		body = t
	}
	if useEditor || seed != "" {
		argv, err := external.EditorCommand()
		if err != nil {
			app.Fail("couldn't start the editor: " + err.Error())
			return
		}
		txt, ok, err := app.EditInEditor(seed)
		if err != nil {
			app.Fail(fmt.Sprintf("couldn't start the editor (%s): %s", argv[0], err))
			return
		}
		if !ok {
			app.Notice("comment canceled (editor exited non-zero)")
			return
		}
		if seed != "" && strings.TrimSpace(txt) == strings.TrimSpace(seed) {
			// quitting the editor on the bare "@login" must not post just
			// the mention
			app.Notice(fmt.Sprintf("comment canceled (nothing added to %s)", strings.TrimSpace(seed)))
			return
		}
		body = txt
	}
	if strings.TrimSpace(body) == "" {
		app.Notice("comment canceled (empty)")
		return
	}
	// one endpoint for both kinds: the issue-comment API is the
	// conversation thread for issues AND pull requests
	app.Flash(fmt.Sprintf("posting the comment on %s...", where))
	if err := m.gh.Comment(m.ctx, repo, number, body); err != nil {
		app.Fail("comment not posted: " + err.Error())
		return
	}
	m.mu.Lock()
	m.appendMyComment(model.Ident{Repo: repo, Number: number}, body)
	m.reloadDetail()
	m.mu.Unlock()
	app.OK("commented on " + where)
	app.Celebrate(false)
	app.Refresh(true)
}

// doTag: pick from the repo's assignable users, then compose in $EDITOR
// seeded with the @mention.
func (m *Model) doTag(app *lockedApp) {
	d := app.Detail()
	var repo model.Repo
	switch v := d.(type) {
	case *model.PR:
		repo = m.repoOf(v)
	case *model.Issue:
		repo = m.repoOf(v)
	default:
		return
	}
	if m.writeRefused(app, repo, "tagging someone on "+repo.String()) {
		return
	}
	users, ok := m.assignable(app, repo)
	if !ok {
		return
	}
	var others []model.Actor
	for _, u := range users {
		if !strings.EqualFold(u.Login, m.me) {
			others = append(others, u)
		}
	}
	if len(others) == 0 {
		app.Notice("no other assignable users found in " + repo.String())
		return
	}
	labels := make([]string, len(others))
	for i, u := range others {
		labels[i] = fmt.Sprintf("@%-20s %s", u.Login, u.Name)
	}
	i := app.Pick("tag whom? ($EDITOR opens with the @mention; quit it unchanged to cancel)", labels)
	if i < 0 {
		app.Notice("tag canceled")
		return
	}
	m.doComment(app, true, "@"+others[i].Login+" ")
}

// mergeMethod is the merge method M uses on a PR into base of repo:
// [merge] methods, else [workflows.release_pr] merge_method, else a
// merge commit.
func (m *Model) mergeMethod(repo model.Repo, base string) string {
	def := "merge"
	if m.cfg.ReleasePR != nil && m.cfg.ReleasePR.MergeMethod != "" {
		def = m.cfg.ReleasePR.MergeMethod
	}
	return m.cfg.Merge.Method(repo, base, def)
}

// doMerge is the M key: merge the open, approved PR, naming its head sha
// so a branch that moved since is refused by GitHub. A workflow may
// refuse (MergeBlock) or run its own confirmation (MergeConfirm).
func (m *Model) doMerge(app *lockedApp) {
	pr, ok := app.Detail().(*model.PR)
	if !ok {
		app.Notice("M merges a PR; open one first")
		return
	}
	repo := m.repoOf(pr)
	where := m.where(repo, pr.Number)
	if m.writeRefused(app, repo, "merging "+where) {
		return
	}
	if !workflow.StaleGate(app, "merge") {
		return
	}
	if why := m.wf.MergeBlock(pr, m.me); why != "" {
		app.Notice(where + ": " + why)
		return
	}
	switch {
	case pr.State == "MERGED":
		app.Notice(where + " is already merged")
		return
	case pr.State != "" && pr.State != "OPEN":
		app.Notice(where + " is " + strings.ToLower(pr.State))
		return
	case pr.IsDraft:
		app.Notice(where + " is a draft")
		return
	case reviewOwed(pr) && !app.LocalApproved(pr):
		app.Notice(where + " is not approved yet (A approves)")
		return
	case pr.ReviewDecision == "" && !app.LocalApproved(pr) && changesRequestedBy(pr) != "":
		// no rule asks for a review, so GitHub would take the merge: a
		// reviewer who asked for changes is still a reason to stop
		app.Notice(fmt.Sprintf("%s: %s requested changes — settle that first (the branch asks for no review, so GitHub would not stop this)", where, changesRequestedBy(pr)))
		return
	case pr.ReviewDecision == "" && !app.LocalApproved(pr) && strings.EqualFold(pr.MergeStateStatus, "BLOCKED"):
		// no review decision and GitHub blocks it: a rule (a code
		// owner's review, a required check) is not met
		app.Notice(where + " can't merge yet: " + m.blockedWhy(pr, "a required check or review is missing"))
		return
	case pr.ReviewDecision == "" && !app.LocalApproved(pr) && !canMergeUnreviewed(pr):
		// with no approval to go by, GitHub's verdict is all there is:
		// wait for it rather than assert that no review is asked for
		app.Notice(fmt.Sprintf("GitHub hasn't worked out whether %s can merge (%s) — try again in a moment", where, text.OrQ(strings.ToLower(pr.MergeStateStatus))))
		return
	case strings.EqualFold(pr.MergeStateStatus, "BLOCKED"):
		// approved, and GitHub still blocks it: say what it waits for
		app.Notice(where + " can't merge yet: " + m.blockedWhy(pr, "GitHub blocks it (a required check or rule has not passed)"))
		return
	case !mergeable[strings.ToUpper(pr.MergeStateStatus)]:
		app.Notice(fmt.Sprintf("%s is not mergeable: GitHub says %s", where, strings.ToLower(pr.MergeStateStatus)))
		return
	}
	head := pr.HeadRefOid
	base := pr.BaseRefName
	if base == "" {
		base = "the base branch"
	}
	what := fmt.Sprintf("merge %s (%s -> %s at %s) with a %s, as %s?", where, text.OrQ(pr.HeadRefName), base, model.ShortSHA(head), m.mergeMethod(repo, pr.BaseRefName), m.me)
	if unreviewed(pr) && !app.LocalApproved(pr) {
		// say it, so a merge nobody reviewed is never a surprise
		what = fmt.Sprintf("nobody has approved this, and %s asks for no review.\n%s", base, what)
	}
	if m.cfg != nil && m.cfg.Reviews.Applies(repo) {
		// [reviews] merge_applies: this merge is a deploy, say it plainly
		what = fmt.Sprintf("MERGING APPLIES: %s deploys on push to %s, so this merge changes what runs.\n%s", repo, base, what)
	}
	ok, handled := m.wf.MergeConfirm(app, pr)
	if !handled {
		ok = app.Confirm(what)
	}
	if !ok {
		app.Notice("merge canceled")
		return
	}
	app.Flash(fmt.Sprintf("merging %s at %s...", where, model.ShortSHA(head)))
	res, err := m.gh.MergePR(m.ctx, repo, pr.Number, head, "", m.mergeMethod(repo, pr.BaseRefName))
	if err != nil {
		app.Fail(fmt.Sprintf("merge of %s failed: %s%s", where, err, deploys.TokenHint(err, "Contents", repo)))
		return
	}
	m.mu.Lock()
	pr.State = "MERGED"
	pr.MergeCommit = &model.MergeCommit{Oid: res.SHA}
	m.detailVer++
	m.noteEdit(model.Ident{Repo: repo, Number: pr.Number}, func(e *pendingEdit) { e.state, e.mergeSHA = "MERGED", res.SHA })
	m.reloadDetail()
	m.mu.Unlock()
	app.OK(fmt.Sprintf("merged %s as %s; D approves a deployment that waits on you", where, model.ShortSHA(res.SHA)))
	app.Celebrate(true)
	app.Refresh(true)
}

// mergeSHA is the merge commit of a merged PR, or "".
func mergeSHA(pr *model.PR) string {
	if pr.MergeCommit != nil {
		return pr.MergeCommit.Oid
	}
	return ""
}

// doDeployApprove is the D key: approve the environment deployments
// waiting on a merged PR's merge commit (from its detail, or a row a
// workflow points at), or on a workflow row of its own (a waiting run,
// RowDeployer), and nothing else.
func (m *Model) doDeployApprove(app *lockedApp) {
	app = app.pinned() // the row, the workflow's target and the PR read as one
	if !workflow.StaleGate(app, "deploy") {
		return
	}
	var pr *model.PR
	if app.CurrentView() == ViewDetail {
		pr, _ = app.Detail().(*model.PR)
		// the listed row may know the merge before the detail does (a
		// release job merged it since the detail was read), or know the
		// merge commit the detail's answer lacked
		if l := app.DetailListed(); pr != nil && l != nil && l.Number == pr.Number &&
			l.State == "MERGED" && mergeSHA(l) != "" && (pr.State != "MERGED" || mergeSHA(pr) == "") {
			pr = l
		}
	} else {
		// a workflow row with deployments of its own (a waiting run) first
		row, sel := app.Selected()
		if sel && m.wf.DeployRow(app, row) {
			return
		}
		pr = m.wf.DeployTarget(app)
		if pr == nil && sel {
			if p, ok := row.Item.(*model.PR); ok && p.State == "MERGED" {
				pr = p
			}
		}
	}
	if pr == nil {
		app.Notice("D approves the deployments of a merged PR or a waiting run; select or open one first")
		return
	}
	repo := m.repoOf(pr)
	where := m.where(repo, pr.Number)
	if m.writeRefused(app, repo, "approving the deployments of "+where) {
		return
	}
	if app.CurrentView() == ViewDetail && (pr.State != "MERGED" || mergeSHA(pr) == "") {
		// a detail left open across a merge (a release NOW merged it
		// meanwhile) still holds the PR as it was: read it again before
		// saying it is not merged
		app.Flash(fmt.Sprintf("re-reading %s...", where))
		fresh, err := m.fetchPRDetail(m.ctx, repo, pr.Number, app.DetailListed())
		if err != nil {
			app.Fail(fmt.Sprintf("couldn't re-read %s: %s", where, err))
			return
		}
		m.mu.Lock()
		if m.detail != nil && sameItem(fresh, m.detail) {
			m.detail = fresh
			m.sawDetail()
			m.detailLoadedAt = fx.Now()
			m.detailVer++
		}
		m.mu.Unlock()
		pr = fresh
	}
	sha := mergeSHA(pr)
	if pr.State == "MERGED" && sha == "" {
		// merged, but this read did not carry the merge commit: never send
		// the approver to M, which would say "already merged, press D"
		app.Notice(where + " is merged; re-reading its merge commit, press D again in a moment")
		app.Refresh(true)
		return
	}
	if pr.State != "MERGED" {
		app.Notice(where + " is not merged yet (M merges it)")
		return
	}
	app.Flash(fmt.Sprintf("reading %s's deploys on %s...", where, model.ShortSHA(sha)))
	st, err := m.deployCache.Fetch(m.ctx, m.gh, repo, sha, true, app.Now())
	if err != nil {
		hint := ""
		if strings.Contains(err.Error(), "not accessible by personal access token") {
			hint = " — your token needs Actions: Read on " + repo.Name
		}
		app.Fail(fmt.Sprintf("couldn't read %s's deploys: %s%s", where, err, hint))
		return
	}
	m.mu.Lock()
	pr.SetShared("deploy", st) // the release workflow's refresh may be cloning this row
	m.detailVer++
	m.mu.Unlock()
	// what is due is approved; a wait left to automation is approved
	// only when nothing else is, and then the question says so
	var mine, left []deploys.Wait
	for _, w := range st.Waits {
		switch {
		case w.Due:
			mine = append(mine, w)
		case w.Mine:
			left = append(left, w)
		}
	}
	early := ""
	switch {
	case len(mine) == 0 && len(left) > 0:
		mine, left = left, nil
		early = fmt.Sprintf("%s reviews %s and is expected to approve it — approve it yourself only if that isn't happening.\n", text.OrQ(st.LeftBy()), strings.Join(envNames(mine), ", "))
	case len(left) > 0:
		early = fmt.Sprintf("%s is left to %s, which reviews it.\n", strings.Join(envNames(left), ", "), text.OrQ(st.LeftBy()))
	}
	if len(mine) == 0 {
		switch {
		case len(st.Waits) > 0:
			app.Notice(fmt.Sprintf("%s: %s on %s, but %s is not a reviewer of %s", where, text.Count(len(st.Waits), "wait"), model.ShortSHA(sha), m.me, strings.Join(st.Envs(), ", ")))
		case st.Phase == "running" || st.Phase == "none":
			app.Notice(fmt.Sprintf("%s: nothing waits on %s yet (%s) — dillodash says when it does", where, model.ShortSHA(sha), st.Text))
			app.RefreshSoon(m.deployRefresh())
		case st.Phase == "done" || st.Phase == "cancelled":
			app.OK(fmt.Sprintf("%s: %s — every run on %s finished", where, st.Text, model.ShortSHA(sha)))
		default:
			app.Notice(fmt.Sprintf("%s: nothing waits on %s — %s (the card lists the runs)", where, model.ShortSHA(sha), st.Text))
		}
		return
	}
	lines := make([]string, len(mine))
	for i, w := range mine {
		lines[i] = fmt.Sprintf("%s (%s %s)", w.EnvName, text.Ellip(text.OrQ(w.Run.Name), 40), runNum(w.Run))
	}
	if !app.Confirm(fmt.Sprintf("%sapprove %s of %s on merge %s as %s?\n%s", early, text.Count(len(mine), "deployment"), where, model.ShortSHA(sha), m.me, strings.Join(lines, "\n"))) {
		app.Notice("deployment approval canceled")
		return
	}
	comment := m.wf.DeployComment(pr, model.ShortSHA(sha))
	if comment == "" {
		comment = fmt.Sprintf("dillodash: %s merged as %s", where, model.ShortSHA(sha))
	}
	app.Flash(fmt.Sprintf("approving %s of %s...", text.Count(len(mine), "deployment"), where))
	done := 0
	var failed []string
	for _, w := range mine {
		if err := m.gh.ApproveDeployments(m.ctx, repo, w.Run.ID, []int64{w.EnvID}, comment); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %s%s", w.EnvName, err, deploys.TokenHint(err, "Deployments", repo)))
			continue
		}
		done++
	}
	m.deployCache.Forget(repo, sha)
	if len(failed) > 0 {
		app.Fail(fmt.Sprintf("approved %d of %d; failed: %s", done, len(mine), strings.Join(failed, "; ")))
	} else {
		names := envNames(mine)
		app.OK(fmt.Sprintf("approved %s of %s (%s); dillodash says when the next environment waits", text.Count(done, "deployment"), where, strings.Join(names, ", ")))
		app.Celebrate(false)
	}
	app.Refresh(true)
	app.RefreshSoon(m.deployRefresh())
}

// ---- changed files / diffs ----

func (m *Model) openFiles(app *lockedApp, keepSelection bool) {
	pr, ok := app.Detail().(*model.PR)
	if !ok {
		return
	}
	repo := m.repoOf(pr)
	where := m.where(repo, pr.Number)
	app.Flash(fmt.Sprintf("loading files of %s...", where))
	files, err := m.gh.PRFiles(m.ctx, repo, pr.Number)
	if err != nil {
		app.Fail(fmt.Sprintf("couldn't load the files of %s: %s", where, err))
		return
	}
	m.mu.Lock()
	m.files = files
	m.view = ViewFiles
	if keepSelection {
		m.fileSel = min(m.fileSel, max(0, len(files)-1))
	} else {
		m.fileSel = 0
		delete(m.glide, "files")
	}
	m.searchQ, m.searchCur, m.hitsKey = "", 0, "" // a search belongs to one page
	m.errText = ""
	if m.statusKind == "spin" {
		m.status = ""
	}
	m.mu.Unlock()
}

// openPatch shows the selected file's diff (lock held).
func (m *Model) openPatch() {
	if len(m.files) == 0 {
		return
	}
	m.patchLines = nil
	m.patchStamp = patchStamp{-1, -1}
	m.patchScroll = 0
	m.searchQ, m.searchCur, m.hitsKey = "", 0, ""
	delete(m.glide, "patch")
	m.view = ViewPatch
}

// openDiffPager shows the whole-PR unified diff in $PAGER.
func (m *Model) openDiffPager(app *lockedApp) {
	pr, ok := app.Detail().(*model.PR)
	if !ok {
		return
	}
	repo := m.repoOf(pr)
	where := m.where(repo, pr.Number)
	app.Flash(fmt.Sprintf("fetching the diff of %s...", where))
	diff, err := m.gh.PRDiff(m.ctx, repo, pr.Number)
	if err != nil {
		app.Fail(fmt.Sprintf("couldn't fetch the diff of %s: %s", where, err))
		return
	}
	path, cleanup, err := external.WriteTempDiff(pr.Number, diff)
	if err != nil {
		app.Fail("couldn't write the diff: " + err.Error())
		return
	}
	defer cleanup()
	pager := append(external.PagerCommand(), path)
	if err := m.RunPager(pager); err != nil {
		app.Fail(external.PagerFailure(pager, err))
	}
	m.mu.Lock()
	if m.statusKind == "spin" {
		m.status = ""
	}
	m.mu.Unlock()
}

// ---- go to, filter, search ----

// gotoRE: "12", "#12", "repo#12" or "owner/repo#12".
var gotoRE = regexp.MustCompile(`^(?:([\w.-]+(?:/[\w.-]+)?)#|#?\s*)(\d+)$`)

// doGoto opens any #N (or repo#N): the PR first, then the issue.
func (m *Model) doGoto(app *lockedApp) {
	txt, _ := app.Prompt("go to # (a number listed in any repo, repo#N or owner/repo#N; Esc cancels):", workflow.PromptOpts{})
	txt = strings.TrimSpace(txt)
	if txt == "" {
		return
	}
	mm := gotoRE.FindStringSubmatch(txt)
	if mm == nil {
		app.Notice(fmt.Sprintf("go to: %q is not a number", txt))
		return
	}
	n, _ := strconv.Atoi(mm[2])
	if len(m.repos) == 0 {
		app.Notice("go to: no repos are configured")
		return
	}
	repo := m.repos[0]
	var listed *model.PR
	// a bare number nothing lists is tried in every followed repo, in
	// the config's order
	tries := append([]model.Repo(nil), m.repos...)
	if mm[1] == "" {
		// a bare number: whatever the list shows under it, in any repo
		// (a release row is not in the reviews repo); several ask which
		cands, prs := m.listedNumbered(n)
		switch {
		case len(cands) == 1:
			repo, listed = cands[0], prs[0]
		case len(cands) > 1:
			labels := make([]string, len(cands))
			for i, r := range cands {
				labels[i] = model.Ident{Repo: r, Number: n}.String()
			}
			i := app.Pick(fmt.Sprintf("go to #%d — listed in %d repos", n, len(cands)), labels)
			if i < 0 || i >= len(cands) {
				app.Notice("go to canceled")
				return
			}
			repo, listed = cands[i], prs[i]
		}
		if len(cands) > 0 {
			tries = []model.Repo{repo}
		}
	}
	if mm[1] != "" {
		found := false
		known := append(append(append([]model.Repo(nil), m.repos...), m.requested...), m.wf.ExtraRepos()...)
		// and the repos of the PRs on screen: an organization's search
		// lists repos no config names, and a row reads "repo#N"
		m.mu.Lock()
		for _, p := range m.allPRs {
			known = append(known, p.Repo)
		}
		m.mu.Unlock()
		for _, r := range known {
			if strings.EqualFold(r.Name, mm[1]) || strings.EqualFold(r.String(), mm[1]) {
				repo, found = r, true
				break
			}
		}
		if !found {
			app.Notice(fmt.Sprintf("go to: no repo named %q in the config", mm[1]))
			return
		}
		tries = []model.Repo{repo}
	}
	m.mu.Lock()
	if p, i := m.listedCopy(model.Ident{Repo: repo, Number: n}); p != nil || i != nil {
		// listed: it opens on this frame, its full read behind it
		kind := "pr"
		if i != nil {
			kind = "issue"
		}
		m.openItem(repo, n, kind, listed)
		m.mu.Unlock()
		return
	}
	m.mu.Unlock()
	if len(tries) == 1 {
		if !m.gotoIn(app, tries[0], n, listed) {
			app.Notice(fmt.Sprintf("no PR or issue #%d in %s", n, tries[0]))
		}
		return
	}
	// several repos: one request says where #n is, then one reads it
	app.Flash(fmt.Sprintf("looking for #%d in %s...", n, text.Count(len(tries), "repo")))
	found, err := m.gh.FindNumber(m.ctx, tries, n)
	if err != nil {
		app.Fail(fmt.Sprintf("couldn't look for #%d: %s", n, err))
		return
	}
	var seen, hidden []string
	for _, r := range tries {
		kind, ok := found[r]
		if !ok {
			hidden = append(hidden, r.String())
			continue
		}
		if kind != "" {
			if !m.openFound(app, r, n, kind, listed) {
				app.Notice(fmt.Sprintf("%s is gone since GitHub listed it", m.where(r, n)))
			}
			return
		}
		seen = append(seen, r.String())
	}
	msg := fmt.Sprintf("no PR or issue #%d in %s", n, strings.Join(seen, ", "))
	switch {
	case len(seen) == 0:
		msg = fmt.Sprintf("couldn't look for #%d: no followed repo is visible to this token (%s)", n, strings.Join(hidden, ", "))
	case len(hidden) > 0:
		msg += "; not visible to this token: " + strings.Join(hidden, ", ")
	}
	app.Notice(msg)
}

// gotoIn opens #n in repo, the PR first, then the issue; false when the
// repo has neither (a failure is reported, and counts as done).
func (m *Model) gotoIn(app *lockedApp, repo model.Repo, n int, listed *model.PR) bool {
	app.Flash(fmt.Sprintf("opening %s...", m.where(repo, n)))
	if m.openFound(app, repo, n, ghapi.FoundPR, listed) {
		return true
	}
	return m.openFound(app, repo, n, ghapi.FoundIssue, listed)
}

// openFound reads #n in repo as kind (ghapi.FoundPR or FoundIssue) and
// opens it; false when repo has no such kind of #n (a failure is
// reported, and counts as done).
func (m *Model) openFound(app *lockedApp, repo model.Repo, n int, kind string, listed *model.PR) bool {
	started := fx.Now()
	if kind == ghapi.FoundPR {
		pr, err := m.fetchPRDetail(m.ctx, repo, n, listed)
		if ghapi.IsNotFound(err) {
			return false
		}
		if err != nil {
			app.Fail(fmt.Sprintf("couldn't open %s: %s", m.where(repo, n), err))
			return true
		}
		m.mu.Lock()
		m.openSeq++ // an open still on its way must not replace this one
		m.dcache.put(pr.Ident(), pr, started)
		m.showDetail(pr, "pr", started, listed)
		m.mu.Unlock()
		return true
	}
	iss, err := m.gh.IssueDetail(m.ctx, repo, n)
	if ghapi.IsNotFound(err) {
		return false
	}
	if err != nil {
		app.Fail(fmt.Sprintf("couldn't open %s: %s", m.where(repo, n), err))
		return true
	}
	iss.Repo = repo
	m.mu.Lock()
	m.openSeq++
	m.showDetail(iss, "issue", started, nil)
	m.mu.Unlock()
	return true
}

// listedNumbered is the repos whose list rows carry #n (a PR or an
// issue), in list order, with the listed PR where the row is one.
func (m *Model) listedNumbered(n int) ([]model.Repo, []*model.PR) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var repos []model.Repo
	var prs []*model.PR
	seen := map[model.Repo]bool{}
	for _, r := range m.rows {
		var num int
		var pr *model.PR
		switch v := r.Item.(type) {
		case *model.PR:
			num, pr = v.Number, v
		case *model.Issue:
			num = v.Number
		default:
			continue
		}
		repo := m.repoOf(r.Item)
		if num != n || seen[repo] {
			continue
		}
		seen[repo] = true
		repos, prs = append(repos, repo), append(prs, pr)
	}
	return repos, prs
}

// startFilter is '/' in the list: a live filter, re-applied as you type.
func (m *Model) startFilter(app *lockedApp) {
	m.mu.Lock()
	before := m.filter
	// typing keeps the row while it matches, else goes to the first
	// match; Esc goes back to the row the filter started from
	m.filterFrom, m.filterHad = m.anchor()
	m.filtering = true
	m.mu.Unlock()
	out, ok := app.Prompt("filter #number, title, author, labels (Enter keeps, Esc restores):", workflow.PromptOpts{
		Initial: before,
		OnChange: func(t string) { // on the UI goroutine, lock held
			m.filter = t
			m.refilter()
		},
	})
	m.mu.Lock()
	m.filtering = false
	if ok {
		m.filter = out
		m.refilter()
	} else {
		m.filter = before
		m.refilter()
		if m.filterHad {
			if i := m.resolve(m.filterFrom, false); i >= 0 {
				m.selected = i
			}
		}
	}
	m.mu.Unlock()
}

// startSearch is '/' in the detail and diff views.
func (m *Model) startSearch(app *lockedApp) {
	what := "this page"
	if app.CurrentView() == ViewPatch {
		what = "this diff"
	}
	q, ok := app.Prompt(fmt.Sprintf("search %s (smartcase; n/N next/prev, Esc clears):", what), workflow.PromptOpts{})
	m.mu.Lock()
	defer m.mu.Unlock()
	if !ok || q == "" {
		m.searchQ = ""
		return
	}
	m.applySearch(q)
}

// ---- urls ----

// currentURL is the web URL of what the cursor is on (lock held).
func (m *Model) currentURL() string {
	if m.view == ViewFortress {
		return m.fortressURL()
	}
	if m.view != ViewList && m.detail != nil {
		suffix := ""
		if m.view == ViewFiles || m.view == ViewPatch {
			suffix = "/files"
		}
		switch d := m.detail.(type) {
		case *model.PR:
			return ghapi.PRURL(m.host, m.repoOf(d), d.Number) + suffix
		case *model.Issue:
			return ghapi.IssueURL(m.host, m.repoOf(d), d.Number)
		}
		return ""
	}
	row, ok := m.Selected()
	if !ok {
		return ""
	}
	if rk, ok := m.wf.RowKinds()[row.Kind]; ok && rk.URL != nil {
		if u := rk.URL(m, row); u != "" {
			return u
		}
	}
	switch v := row.Item.(type) {
	case *model.PR:
		return ghapi.PRURL(m.host, m.repoOf(v), v.Number)
	case *model.Issue:
		return ghapi.IssueURL(m.host, m.repoOf(v), v.Number)
	}
	return ""
}

func (m *Model) copyURL() {
	url := m.currentURL()
	if url == "" {
		return
	}
	if m.refuseLink(url, "copied") {
		return
	}
	if where := m.copy(url); where != "" {
		m.ok(fmt.Sprintf("copied %s to the %s", url, where))
	} else {
		m.notice("couldn't copy — the URL is " + url)
	}
}

func (m *Model) openInBrowser() { m.openOrCopy(m.currentURL()) }

// refuseLink says so and reports true when url is not an http(s) link
// (external.WebLink): a workflow's URL comes from GitHub's data, and the
// system opener runs any other scheme's handler.
func (m *Model) refuseLink(url, verb string) bool {
	if external.WebLink(url) {
		return false
	}
	m.notice(fmt.Sprintf("not %s: %q is not an http(s) link", verb, text.Ellip(url, 80)))
	return true
}

// openOrCopy opens url in a browser, else copies it, else shows it.
func (m *Model) openOrCopy(url string) {
	if url == "" {
		return
	}
	if m.refuseLink(url, "opened") {
		return
	}
	if m.openURL(url) {
		m.ok("opened " + url)
		return
	}
	if where := m.copy(url); where != "" {
		m.ok(fmt.Sprintf("no browser on this host (SSH?) — copied %s to the %s", url, where))
	} else {
		m.notice("no browser here — the URL is " + url)
	}
}

// envNames is the sorted, deduplicated environment names of the waits.
func envNames(waits []deploys.Wait) []string {
	set := map[string]bool{}
	for _, w := range waits {
		set[w.EnvName] = true
	}
	names := make([]string, 0, len(set))
	for e := range set {
		names = append(names, e)
	}
	sort.Strings(names)
	return names
}
