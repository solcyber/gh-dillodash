package releasepr

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/deploys"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/keymap"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// EnrichDetail carries the release annotations from the listed row (or
// the state's row with the same identity) onto the freshly fetched
// detail PR, so the hooks that get only the detail still know it is a
// release.
func (w *Workflow) EnrichDetail(_ context.Context, _ ghapi.Client, pr, listed *model.PR) {
	if pr == nil {
		return
	}
	src := listed
	if InfoOf(src) == nil {
		src = w.Current().Find(pr.Ident())
	}
	if src == nil || InfoOf(src) == nil {
		return
	}
	for _, k := range []string{ExtRel, ExtDeploy, ExtCI, ExtIcon} {
		if v := src.Get(k); v != nil {
			pr.Set(k, v)
		}
	}
}

// Approve is the a key on a release PR: an approving review queues it
// for the maintenance window; the NOW path also posts the release-now
// command with a reason (an approver's emergency). A hotfix lists NOW
// first: it is an emergency by definition. A release you already
// approved for this head is queued already, so A offers only NOW, and
// posts the command without a second review (a release bumped from the
// window, say). Every question shows exactly what will be posted; the
// review goes first, and a failed comment after it says so. Returns
// false for anything that is not a release PR.
func (w *Workflow) Approve(app workflow.App, pr, listed *model.PR) bool {
	st := w.stateOf(app)
	info, sure := w.classify(pr, listed, st)
	wh := where(pr)
	switch sure {
	case NotRelease:
		return false
	case MaybeRelease:
		// Shaped like a release, but the release repos are not read yet:
		// never fall through to a plain review (or to "already approved")
		// on what is probably a release.
		app.Notice(fmt.Sprintf("couldn't read release state for %s yet — press %s and retry", wh, keymap.S(keymap.Refresh)))
		return true
	}
	state := pr.State
	if state == "" {
		state = "OPEN"
	}
	if state != "OPEN" {
		app.Notice(fmt.Sprintf("%s is %s — nothing to approve.", wh, strings.ToLower(state)))
		return true
	}
	if w.NotARelease(pr) {
		app.Notice(fmt.Sprintf("%s is %s — nothing to approve here", wh, w.NotAReleaseWhy(pr)))
		return true
	}
	if pr.IsDraft {
		app.Notice(fmt.Sprintf("%s is a draft — GitHub refuses reviews on drafts.", wh))
		return true
	}
	me := app.Me()
	if strings.EqualFold(pr.Author.Login, me) {
		app.Notice(fmt.Sprintf("you authored %s — a release needs another approver's review.", wh))
		return true
	}
	kind := info.Kind
	if kind == "" {
		kind = w.Kind(pr)
	}
	cmd := w.cfg.ReleaseNowCommand
	// an approving review queues a release only from an approver, and the
	// command is accepted only from one: refuse before the menu
	what := "approving " + wh
	if workflow.IApproved(app, pr) {
		what = cmd
	}
	if !workflow.PostGuard(app, what) {
		return true
	}
	queues := w.cfg.ApprovalQueuesForWindow && w.win != nil && kind != KindHotfix // a hotfix never queues
	night := w.NightPhrase(app.Now())
	nowLabel := fmt.Sprintf("release NOW (%s) — real emergencies only", cmd)
	// set_approve: the whole release leads the menu (set.go)
	members, left, set := w.releaseSet(app, pr)
	var setLabels, setPaths []string
	if set {
		toApprove := false
		for _, m := range members {
			toApprove = toApprove || !m.approved
		}
		if queues && toApprove { // every review posted already: nothing to queue
			setLabels, setPaths = append(setLabels, setQueueLabel(len(members), night)), append(setPaths, "setqueue")
		}
		// the set's NOW only where the manifest repo keeps the lane order:
		// without it the commands would all start at once
		if w.cfg.ServerLane {
			setLabels, setPaths = append(setLabels, setNowLabel(len(members))), append(setPaths, "setnow")
		}
		set = len(setLabels) > 0
	}
	runSet := func(path string) {
		w.approveSet(app, members, left, path == "setnow", queues)
	}
	if workflow.IApproved(app, pr) {
		return w.approvedNow(app, pr, wh, me, nowLabel, queues, setLabels, setPaths, runSet)
	}
	queueLabel := fmt.Sprintf("queue it for %s window (approve review) — the normal path", night)
	if !queues {
		queueLabel = "approve review only — the release waits for its merge (M)"
	}
	var labels, paths []string
	var title string
	if kind == KindHotfix {
		labels, paths = []string{nowLabel, queueLabel}, []string{"now", "queue"}
		title = fmt.Sprintf("%s is a hotfix — an emergency by definition: approve and post %s with a reason", wh, cmd)
	} else {
		labels, paths = []string{queueLabel, nowLabel}, []string{"queue", "now"}
		if queues {
			title = fmt.Sprintf("%s is a release — an approving review QUEUES it for %s maintenance window", wh, night)
		} else {
			title = fmt.Sprintf("%s is a release — an approving review lets M merge it", wh)
		}
	}
	labels, paths = append(labels, changesLabel), append(paths, "changes")
	if set {
		labels, paths = append(append([]string{}, setLabels...), labels...), append(append([]string{}, setPaths...), paths...)
		title = fmt.Sprintf("%d releases are ready — one approval can take them all, in lane order; or %s alone", len(members), wh)
	}
	i := app.Pick(title, labels)
	if i < 0 || i >= len(paths) {
		app.Notice("approve canceled")
		return true
	}
	path := paths[i]
	if path == "setqueue" || path == "setnow" {
		runSet(path)
		return true
	}
	if path == "changes" {
		w.requestChanges(app, pr, wh)
		return true
	}
	body := ""
	if path == "now" {
		if !w.laneWait(app, pr) {
			return true
		}
		var ok bool
		if body, ok = w.nowBody(app, fmt.Sprintf("approve %s and post that as %s?", wh, me)+w.blockedWarning(pr)); !ok {
			return true
		}
	} else {
		q := fmt.Sprintf("approve %s as %s?", wh, me)
		if queues {
			q = fmt.Sprintf("approve %s as %s? (queues the release for %s window)", wh, me, night)
		}
		q += partialWarning(pr)
		workflow.PrimeHead(app, pr)
		if !app.Confirm(q) {
			workflow.ForgetHead(pr)
			app.Notice("approve canceled")
			return true
		}
	}
	app.Flash(fmt.Sprintf("approving %s as %s...", wh, me))
	if body != "" {
		// the review is pinned to the head shown; the release-now after
		// it is not, so a head that can't be re-read refuses both
		if !workflow.HeadStillForCommand(app, pr, "approval and "+w.cfg.ReleaseNowCommand) {
			return true
		}
	} else if !workflow.HeadStill(app, pr, "approval") {
		return true
	}
	if err := app.GH().Approve(app.Context(), pr.Repo, pr.Number, "", pr.HeadRefOid); err != nil {
		app.Fail(fmt.Sprintf("review approval of %s failed: %s", wh, err))
		return true
	}
	app.MarkApproved(pr)
	if body != "" {
		lead := "approved " + wh
		if queues {
			lead += " (it is queued for the window)"
		}
		w.postNow(app, pr, body, lead+", but", "approved "+wh+" and", "approved "+wh+",")
	} else {
		if queues {
			app.OK(fmt.Sprintf("approved %s as %s — queued for %s window", wh, me, night))
		} else {
			app.OK(fmt.Sprintf("approved %s as %s — M merges it", wh, me))
		}
		app.Celebrate(true)
	}
	app.Refresh(true)
	return true
}

// approvedNow is a on a release you approved for this head: the review
// stands (and queues it, where approvals queue), so the only thing left
// to offer is NOW, which posts the command and no second review. A
// release already on its way has nothing left to post.
func (w *Workflow) approvedNow(app workflow.App, pr *model.PR, wh, me, nowLabel string, queues bool, setLabels, setPaths []string, runSet func(string)) bool {
	if w.inFlight(pr) {
		// on its way, unless nobody picked the command up: then the only
		// thing left is to tell the manifest repo about it
		if id, at, ok := w.unpicked(pr, app.Now()); ok {
			title := fmt.Sprintf("%s: the %s posted %s ago has no run — the manifest repo was never told", wh, w.cfg.ReleaseNowCommand, ago(app.Now().Sub(at)))
			if app.Pick(title, []string{fmt.Sprintf("fire %s for that comment (no new comment, no review)", w.cfg.ReleaseNowDispatchEvent)}) != 0 {
				app.Notice("dispatch canceled")
				return true
			}
			w.refire(app, pr, wh, id)
			return true
		}
		app.Notice(fmt.Sprintf("%s is approved by you and already on its way — nothing to post", wh))
		return true
	}
	stands := "your approval of this head stands"
	if queues {
		stands += " and queues it"
	}
	title := fmt.Sprintf("%s is already approved by you — %s; NOW posts %s without a second review", wh, stands, w.cfg.ReleaseNowCommand)
	if slices.Contains(setPaths, "setnow") {
		title = fmt.Sprintf("%s is already approved by you, and the whole release can go together, in lane order — or %s alone", wh, wh)
	} else if len(setPaths) > 0 {
		title = fmt.Sprintf("%s is already approved by you — %s; the other releases that are ready can be approved with it in one go", wh, stands)
	}
	pick := app.Pick(title, append(append([]string{}, setLabels...), nowLabel, dismissLabel, changesLabel))
	if pick >= 0 && pick < len(setPaths) {
		runSet(setPaths[pick])
		return true
	}
	if pick >= len(setPaths) {
		pick -= len(setPaths)
	}
	switch pick {
	case 0:
	case 1:
		w.dismissMine(app, pr, wh)
		return true
	case 2:
		w.requestChanges(app, pr, wh)
		return true
	default:
		app.Notice("approve canceled")
		return true
	}
	if !w.laneWait(app, pr) {
		return true
	}
	body, ok := w.nowBody(app, fmt.Sprintf("post that on %s as %s? (no second review: yours stands)", wh, me)+w.blockedWarning(pr))
	if !ok {
		return true
	}
	// your approval was of the head you read then; the command releases
	// whatever the head is now
	if !workflow.HeadStillForCommand(app, pr, w.cfg.ReleaseNowCommand) {
		return true
	}
	w.postNow(app, pr, body, wh+":", wh+":", wh+":")
	app.Refresh(true)
	return true
}

// The review choices A offers beside approve and NOW.
const (
	changesLabel = "request changes — takes it out of the window, with a reason"
	dismissLabel = "dismiss my approval — takes it out of the queue; A approves it again to re-queue"
)

// ago is a short duration ("3m", "1h05m").
func ago(d time.Duration) string {
	d = d.Round(time.Minute)
	if d < time.Hour {
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
}

// nowBody asks for the release-now reason and confirms the exact
// comment with question; ok false (and the status line says why) on a
// cancel or a body the grammar refuses.
func (w *Workflow) nowBody(app workflow.App, question string) (string, bool) {
	cmd, minLen := w.cfg.ReleaseNowCommand, w.cfg.ReleaseNowMinReason
	reason, ok := app.Prompt(fmt.Sprintf("Why can't this wait for the window? The reason is posted on the PR with the command (at least %d characters, no double quotes); Esc cancels:", minLen),
		workflow.PromptOpts{MinLen: minLen, Forbid: `"`, Note: "the reason is posted with " + cmd})
	if !ok {
		app.Notice("approve canceled")
		return "", false
	}
	if len([]rune(reason)) < minLen || strings.Contains(reason, `"`) {
		app.Fail(fmt.Sprintf("approve canceled — the reason needs at least %d characters and no double quotes", minLen))
		return "", false
	}
	body := fmt.Sprintf(`%s "%s"`, cmd, reason)
	if !w.nowRE.MatchString(body) {
		app.Fail(fmt.Sprintf("approve canceled — %q does not match the %s grammar", body, cmd))
		return "", false
	}
	if !app.Confirm(body + "\n" + question) {
		app.Notice("approve canceled")
		return "", false
	}
	return body, true
}

// postNow posts the release-now body on pr and tells the manifest repo.
// The leads open each status line: failLead before "<cmd> NOT posted",
// toldLead before "posted <cmd>, but … was not told", okLead before
// "posted <cmd> as …", so a status line says whether this keystroke
// also approved the release.
func (w *Workflow) postNow(app workflow.App, pr *model.PR, body, failLead, toldLead, okLead string) {
	cmd, me := w.cfg.ReleaseNowCommand, app.Me()
	id, unsure, err := workflow.Post(app, pr.Repo, pr.Number, body)
	if err != nil {
		workflow.PostFailed(app, failLead+" ", cmd, unsure, err)
		return
	}
	w.noteComment(pr, app.Now(), id)
	// Comment mode: the app repo's own workflow sees the comment and
	// tells the manifest repo. The release is on its way from here, and
	// A fires the dispatch by hand only when no run shows in time.
	if target := w.manifestRepo(app); w.cfg.ReleaseNowCommentOnly && !target.IsZero() {
		w.notePosted(pr, app.Now(), true)
		app.OK(fmt.Sprintf("%s posted %s as %s — the repo's own workflow tells %s", okLead, cmd, me, target))
		app.Launch()
		w.offerSlotCancel(app, pr)
		return
	}
	// The comment lives in the release repo, whose events never reach
	// the manifest repo's workflows, so tell them: a repository_dispatch
	// naming the comment. The receiving side re-derives everything from
	// the comment by id; the payload is only a pointer to it.
	if target := w.manifestRepo(app); w.cfg.ReleaseNowDispatch && !target.IsZero() {
		payload := map[string]any{"repo": pr.Repo.Name, "pr": pr.Number, "comment_id": id}
		app.Flash(fmt.Sprintf("posted %s — telling %s...", cmd, target))
		if err := app.GH().Dispatch(app.Context(), target, w.cfg.ReleaseNowDispatchEvent, payload); err != nil {
			if ghapi.Ambiguous(err) {
				// GitHub may have taken the dispatch: a merge by hand on
				// top of a release the conductor started is the worse error
				w.notePosted(pr, app.Now(), true)
				app.Fail(fmt.Sprintf("%s posted %s; telling %s may have failed (%s) — watch the row: press M only if the release has not started in two minutes",
					toldLead, cmd, target, err))
				app.RefreshSoon(45 * time.Second)
				return
			}
			w.notePosted(pr, app.Now(), false)
			app.Fail(fmt.Sprintf("%s posted %s, but %s was not told (%s): press M to merge by hand",
				toldLead, cmd, target, err))
			return
		}
		w.notePosted(pr, app.Now(), true) // the release is in flight from here
		app.OK(fmt.Sprintf("%s posted %s as %s and told %s", okLead, cmd, me, target))
	} else {
		w.notePosted(pr, app.Now(), true)
		app.OK(fmt.Sprintf("%s posted %s as %s", okLead, cmd, me))
	}
	app.Launch()
	w.offerSlotCancel(app, pr)
}

// offerSlotCancel follows a release NOW on a release that holds a slot
// on a manifest: the conductor would otherwise reach the slot and find
// the release merged already, so the same flow offers the cancel of
// its item (y/N), posted on the manifest like w's.
func (w *Workflow) offerSlotCancel(app workflow.App, pr *model.PR) {
	if w.win == nil {
		return
	}
	prov, _ := app.State(WindowName).(workflow.ManifestItemProvider)
	if prov == nil {
		return
	}
	it, ok := prov.ManifestItem(pr.Repo.Name, pr.Number)
	if !ok || it.Issue == 0 || (it.Final != nil && *it.Final) || !slotted(it) {
		return
	}
	id := it.ID
	if !strings.HasPrefix(id, "rel:") {
		id = fmt.Sprintf("rel:%s#%d", pr.Repo.Name, pr.Number)
	}
	text := w.win.CancelCommand + " " + id
	slot := "its slot"
	if t, err := time.Parse(time.RFC3339, it.StartUTC); err == nil {
		slot = "its " + w.win.Local().In(t).Format("15:04") + " slot"
		if it.StartIsEstimate {
			slot = "a place in the lane (est. " + w.win.Local().In(t).Format("15:04") + ")"
		}
	}
	repo := w.manifestRepo(app)
	if repo.IsZero() {
		return
	}
	workflow.WarmMembership(app)
	if !app.Confirm(fmt.Sprintf("%s also holds %s on manifest #%d (%s): post %s there, so the window does not pick up a merged release?",
		where(pr), slot, it.Issue, it.Night, text)) {
		app.Notice(fmt.Sprintf("%s not posted — the window still lists %s", text, where(pr)))
		return
	}
	if !workflow.PostGuard(app, text) {
		return
	}
	if _, unsure, err := workflow.Post(app, repo, it.Issue, text); err != nil {
		workflow.PostFailed(app, "", fmt.Sprintf("%s on #%d", text, it.Issue), unsure, err)
		return
	}
	app.OK(fmt.Sprintf("posted %s on #%d; the conductor replies there within a minute", text, it.Issue))
	app.RefreshSoon(45 * time.Second)
}

// slotted reports a manifest item that holds a slot still ahead: the
// scheduler's scheduled flag, or a status that is not an outcome yet.
func slotted(it workflow.ManifestItem) bool {
	if strings.EqualFold(it.Flag, "scheduled") {
		s := strings.ToLower(strings.TrimSpace(it.Status))
		return s == "" || strings.HasPrefix(s, "scheduled") || strings.HasPrefix(s, "waiting")
	}
	return false
}

// manifestRepo is where the release-now dispatch goes: the window
// workflow's manifest repo, else the first review repo (the loader's own
// default), and nothing when there is no window workflow to tell.
func (w *Workflow) manifestRepo(app workflow.App) model.Repo {
	if w.win == nil {
		return model.Repo{}
	}
	if !w.win.ManifestRepo.IsZero() {
		return w.win.ManifestRepo
	}
	if repos := app.Repos(); len(repos) > 0 {
		return repos[0]
	}
	return model.Repo{}
}

// MergeBlock is why M must refuse a release PR, or "" (also "" for a
// PR that is not a release: the core's own rules apply then).
func (w *Workflow) MergeBlock(pr *model.PR, me string) string {
	if pr == nil {
		return ""
	}
	_, sure := w.classify(pr, nil, w.Current())
	if sure == NotRelease {
		return ""
	}
	state := pr.State
	if state == "" {
		state = "OPEN"
	}
	if state == "MERGED" {
		return "already merged (D approves its waiting deployments)"
	}
	if state != "OPEN" {
		return "the PR is " + strings.ToLower(state)
	}
	if sure == MaybeRelease {
		return "couldn't read release state yet — press r and retry"
	}
	if w.NotARelease(pr) {
		return w.NotAReleaseWhy(pr)
	}
	if pr.IsDraft {
		return "a draft cannot be merged"
	}
	switch w.Label(pr, me, false) {
	case LabelNeeds, model.LabelChanges, model.LabelDraft:
		return "needs an approving review first (A)"
	}
	mss := pr.MergeStateStatus
	if mss == "" {
		mss = "UNKNOWN"
	}
	if !mergeable[mss] {
		return fmt.Sprintf("GitHub says the PR is %s; merge it on GitHub if that is wrong", mss)
	}
	return ""
}

// MergeConfirm asks before M merges a release: inside the release
// window once; outside it the merge is an emergency and asks for that
// explicitly (the release-now reason belongs on the PR first). Not
// handled for other PRs.
func (w *Workflow) MergeConfirm(app workflow.App, pr *model.PR) (ok bool, handled bool) {
	if pr == nil {
		return false, false
	}
	if _, sure := w.classify(pr, app.DetailListed(), w.stateOf(app)); sure != IsRelease {
		return false, false
	}
	wh := where(pr)
	head := pr.HeadRefName
	if head == "" {
		head = "?"
	}
	base := pr.BaseRefName
	if base == "" {
		base = w.cfg.ProductionBranch
	}
	how := "as a merge commit"
	switch method := app.Config().Merge.Method(pr.Repo, base, w.cfg.MergeMethod); method {
	case "squash", "rebase":
		how = "with a " + method
	}
	what := fmt.Sprintf("merge %s (%s -> %s at %s) %s? This DEPLOYS production.", wh, head, base, model.ShortSHA(pr.HeadRefOid), how)
	if w.InReleaseWindow(app.Now()) {
		return app.Confirm(what), true
	}
	// Outside the window a release goes with release NOW, which posts the
	// command and tells the manifest repo; merging by hand is the last
	// resort, for when that dispatch can't fire.
	if w.cfg.ReleaseNowDispatch && !w.manifestRepo(app).IsZero() && !w.dispatchFailed(pr) {
		how := "posts %s and tells %s; %s merges by hand only when that dispatch can't fire"
		if w.cfg.ReleaseNowCommentOnly {
			how = "posts %s, which tells %s; %s merges by hand only when no run picks it up in five minutes"
		}
		app.Notice(fmt.Sprintf("%s: use %s — release NOW "+how,
			wh, keymap.S(keymap.Approve), w.cfg.ReleaseNowCommand, w.manifestRepo(app), keymap.S(keymap.Merge)))
		return false, true
	}
	slot := "the window"
	if w.win != nil {
		slot = "the " + w.win.Local().T(w.win.Start) + " window"
	}
	i := app.Pick(fmt.Sprintf("%s: it is outside %s - merging now is an emergency release", wh, slot),
		[]string{"cancel - wait for the window",
			fmt.Sprintf("merge NOW anyway (the %s reason must already be on the PR)", w.cfg.ReleaseNowCommand)})
	if i != 1 {
		return false, true
	}
	return app.Confirm(what), true
}

// DeployTarget is the selected merged release row in the list view, for
// D; nil otherwise (the core then looks at the selection itself).
func (w *Workflow) DeployTarget(app workflow.App) *model.PR {
	if app.CurrentView() != "list" {
		return nil
	}
	row, ok := app.Selected()
	if !ok || row.Kind != RowRelease {
		return nil
	}
	pr, ok := row.Item.(*model.PR)
	if !ok || pr.State != "MERGED" || w.NotARelease(pr) {
		return nil
	}
	return pr
}

// DeployComment is the comment on a release's deployment approvals.
func (w *Workflow) DeployComment(pr *model.PR, sha string) string {
	if pr == nil || InfoOf(pr) == nil {
		return ""
	}
	return w.cfg.DeployComment(pr.Repo, pr.Number, sha)
}

// deployOf is a release's deploy state, from the listed row first (the
// core updates it after D) then the PR itself.
func deployOf(pr, listed *model.PR) (deploys.State, bool) {
	if listed != nil {
		if d, ok := listed.Get(ExtDeploy).(deploys.State); ok {
			return d, true
		}
	}
	if pr != nil {
		if d, ok := pr.Get(ExtDeploy).(deploys.State); ok {
			return d, true
		}
	}
	return deploys.State{}, false
}

// partialWarning is an approve question's warning when GitHub answered
// for the release in part: the board has not seen its CI, reviews or
// merge state, so it cannot have checked them.
func partialWarning(pr *model.PR) string {
	if pr.ReadInPart == "" {
		return ""
	}
	return "\nwarning: GitHub read it in part (" + pr.ReadInPart + "): its CI, reviews and merge state are not shown here; check them on GitHub first"
}

// blockedWarning is a NOW question's warning when the release job will
// refuse the release (blockedWhy), "" otherwise; and partialWarning.
func (w *Workflow) blockedWarning(pr *model.PR) string {
	return w.gateWarning(pr) + partialWarning(pr)
}

func (w *Workflow) gateWarning(pr *model.PR) string {
	what, _ := w.blockedWhy(pr)
	switch {
	case what == "":
		return ""
	case strings.HasPrefix(what, "conflicts with "):
		return "\nwarning: it " + what + ": the release job will refuse it until it is re-cut"
	case what == "no gate line":
		return "\nwarning: its body has no gate line: the release job will refuse it until a re-cut writes one"
	}
	return "\nwarning: its body says \"" + what + "\": the release job will refuse it until a fix or an unblocking line"
}
