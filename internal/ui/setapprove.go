package ui

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/keymap"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/widgets"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// A set approve: m marks PR rows in the list, each at the head on
// screen; A with marks approves exactly the marked PRs in one confirm.
// Each member gets what A would post on it with nothing to ask: a review
// pinned to the marked head, and on a terraform PR the plain /approve
// before it. Anything that needs a question (a destroy count, a reason,
// a choice) is left out with why, and so is a PR whose head moved or that
// was retargeted since it was marked: its mark stays, and m once it is
// opened again takes it again.
// Every mark is read again at A, listed or not: one closed or merged
// since is named and unmarked, and an open one off the list is left out.

// marked is one mark: the PR as listed and the diff it was marked at.
type marked struct {
	id     model.Ident
	at     markedAt
	listed *model.PR
}

// markedAt is a PR's diff as the viewer read it: its head against its
// base. A retarget keeps the head and changes the diff, so a mark and an
// open record both.
type markedAt struct{ sha, base string }

// atOf is pr's diff now.
func atOf(pr *model.PR) markedAt { return markedAt{pr.HeadRefOid, pr.BaseRefName} }

// retargeted says pr's base is no longer the one read at at; either
// side empty can't be told (false), as for a head.
func (at markedAt) retargeted(pr *model.PR) bool {
	return at.base != "" && pr.BaseRefName != "" && at.base != pr.BaseRefName
}

// same says pr's diff is still the one read at at: head and base.
func (at markedAt) same(pr *model.PR) bool {
	return !model.ShaMoved(at.sha, pr.HeadRefOid) && !at.retargeted(pr)
}

// markRefusal is why pr can't be marked, "" when it can.
func (m *Model) markRefusal(pr *model.PR) string {
	switch {
	case pr.State != "" && pr.State != "OPEN":
		return "it is " + strings.ToLower(pr.State)
	case pr.IsDraft:
		return "a draft — GitHub refuses reviews on drafts"
	case m.me != "" && strings.EqualFold(pr.Author.Login, m.me):
		return "you authored it"
	case pr.HeadRefOid == "":
		return "its head isn't read yet"
	case m.wf.ReleaseShaped(pr):
		return "a release — its own " + keymap.S(keymap.Approve) + " approves it with its set"
	}
	if label, _, _, _ := m.decision(pr, nil); label == model.LabelNoReview {
		return "it needs no review"
	}
	return ""
}

// marksEscWindow is how soon a second Esc must follow the first to clear
// the marks, in seconds.
const marksEscWindow = 3.0

// sawDetail records the head and base the open detail shows (lock
// held): m takes only a diff the viewer opened.
func (m *Model) sawDetail() {
	pr, ok := m.detail.(*model.PR)
	if !ok || pr == nil || m.view != ViewDetail || pr.HeadRefOid == "" {
		return
	}
	if m.opened == nil {
		m.opened = map[model.Ident]markedAt{}
	}
	m.opened[pr.Ident()] = atOf(pr)
}

// markRefusal under the lock, for the action goroutine.
func (a *lockedApp) markRefusal(pr *model.PR) string {
	defer a.lock()()
	return a.m.markRefusal(pr)
}

// doMark is m in the list: mark the selected PR at its head, or unmark it.
func doMark(m *Model, _ widgets.Key, _ int, _ *lockedApp) tea.Cmd {
	row, ok := m.Selected()
	pr, isPR := row.Item.(*model.PR)
	if !ok || row.Kind != "pr" || !isPR || pr == nil {
		m.notice("m marks a PR row; " + keymap.S(keymap.Approve) + " then approves the marked PRs together")
		return nil
	}
	where := m.where(m.repoOf(pr), pr.Number)
	id := pr.Ident()
	if at, on := m.marks[id]; on && at.same(pr) {
		delete(m.marks, id)
		m.setStatus(fmt.Sprintf("unmarked %s — %s", where, m.markCount()))
		return nil
	}
	// a moved or retargeted mark is taken again, like a new one
	if why := m.markRefusal(pr); why != "" {
		m.notice(fmt.Sprintf("%s can't be marked: %s", where, why))
		return nil
	}
	seen, opened := m.opened[id]
	what := ""
	switch {
	case !opened || seen.sha == "":
		what = "you haven't opened it"
	case model.ShaMoved(seen.sha, pr.HeadRefOid):
		// either side may be the newer one: say what each shows
		what = fmt.Sprintf("the list shows it at %s, you opened %s", model.ShortSHA(pr.HeadRefOid), model.ShortSHA(seen.sha))
	case seen.retargeted(pr):
		what = fmt.Sprintf("the list shows it against %s, you opened it against %s", pr.BaseRefName, seen.base)
	}
	switch {
	case !opened || seen.sha == "":
		// a mark approves a diff: the head the viewer read, on its base
		m.notice(fmt.Sprintf("%s can't be marked yet: %s — enter opens it at %s, then m", where, what, model.ShortSHA(pr.HeadRefOid)))
		return nil
	case what != "":
		m.notice(fmt.Sprintf("%s can't be marked yet: %s — enter opens it again (r first if the list is behind), then m", where, what))
		return nil
	}
	if m.marks == nil {
		m.marks = map[model.Ident]markedAt{}
	}
	if seen.base == "" {
		seen.base = pr.BaseRefName
	}
	m.marks[id] = markedAt{pr.HeadRefOid, seen.base}
	m.setStatus(fmt.Sprintf("marked %s at %s — %s", where, model.ShortSHA(pr.HeadRefOid), m.markCount()))
	return nil
}

func (m *Model) markCount() string {
	switch n := len(m.marks); n {
	case 0:
		return "nothing marked"
	case 1:
		return "1 marked; " + keymap.S(keymap.Approve) + " approves it"
	default:
		return fmt.Sprintf("%d marked; %s approves them together", n, keymap.S(keymap.Approve))
	}
}

// offerMark names m's chip: the count while anything is marked.
func (m *Model) offerMark() (string, bool) {
	if n := len(m.marks); n > 0 {
		return fmt.Sprintf("mark · %d marked, %s approves", n, keymap.S(keymap.Approve)), true
	}
	row, ok := m.Selected()
	if pr, isPR := row.Item.(*model.PR); ok && row.Kind == "pr" && isPR && pr != nil && m.markRefusal(pr) == "" {
		return "mark", true
	}
	return "", false
}

// markOf is the diff pr was marked at, and whether it is marked.
func (m *Model) markOf(pr *model.PR) (markedAt, bool) {
	if pr == nil {
		return markedAt{}, false
	}
	at, on := m.marks[pr.Ident()]
	return at, on
}

// markSnapshot is every mark for the action goroutine: the listed ones
// in list order, each with a copy of its row, then those whose PR left
// the list (listed nil), which A reads again by ident so a mark never
// outlives its PR unseen.
func (m *Model) markSnapshot() []marked {
	var out []marked
	seen := map[model.Ident]bool{}
	for _, p := range m.allPRs {
		id := p.Ident()
		if at, on := m.marks[id]; on && !seen[id] {
			seen[id] = true
			out = append(out, marked{id: id, at: at, listed: clonePRList([]*model.PR{p})[0]})
		}
	}
	var gone []model.Ident
	for id := range m.marks {
		if !seen[id] {
			gone = append(gone, id)
		}
	}
	sort.Slice(gone, func(i, j int) bool {
		if a, b := gone[i].Repo.String(), gone[j].Repo.String(); a != b {
			return a < b
		}
		return gone[i].Number < gone[j].Number
	})
	for _, id := range gone {
		out = append(out, marked{id: id, at: m.marks[id]})
	}
	return out
}

// unmark drops one mark (lock taken): the PR was approved, or has
// nothing left for a set (closed, merged, approved already).
func (a *lockedApp) unmark(id model.Ident) {
	defer a.lock()()
	delete(a.m.marks, id)
}

// setMember is one PR of a set approve: what posts on it.
type setMember struct {
	id    model.Ident
	where string
	pr    *model.PR // read again just now, at the marked head
	item  workflow.SetItem
	owner workflow.SetApprover // nil: a review alone
}

// desc is the member's line in the confirm.
func (s setMember) desc() string {
	cmd := s.item.Command
	if f := strings.Fields(cmd); len(f) == 2 && len(f[1]) > 12 {
		cmd = f[0] + " " + f[1][:12] + "…" // the id's head names it; A alone shows it whole
	}
	switch {
	case s.item.Command != "" && s.item.Reviewed:
		return fmt.Sprintf("%s (your review stands) · %s", cmd, s.item.Note)
	case s.item.Command != "":
		return fmt.Sprintf("%s + review · %s", cmd, s.item.Note)
	case s.item.Note != "":
		return "review · " + s.item.Note
	}
	return "review"
}

// doSetApprove approves the marked PRs (the action goroutine).
func (m *Model) doSetApprove(app *lockedApp, marks []marked) {
	if !workflow.StaleGate(app, "approve") {
		return
	}
	var members []setMember
	var left []string
	var kept []string // of left: the PRs still marked, named for the status
	app.Flash(fmt.Sprintf("reading the %d marked PRs again...", len(marks)))
	for _, mk := range marks {
		repo := mk.id.Repo
		if mk.listed != nil {
			repo = m.repoOf(mk.listed)
		}
		where := m.where(repo, mk.id.Number)
		out := func(why string) {
			left = append(left, where+" ("+why+")")
			kept = append(kept, where)
		}
		drop := func(why string) {
			left = append(left, where+" ("+why+" — unmarked)")
			app.unmark(mk.id)
		}
		if cfg := app.Config(); cfg != nil && !cfg.GitHub.WriteAllowed(repo) {
			out("not in [github] allowed_repos")
			continue
		}
		pr, err := m.fetchPRDetail(m.ctx, repo, mk.id.Number, mk.listed)
		if err != nil {
			out("couldn't read it: " + err.Error())
			continue
		}
		if pr.State != "" && pr.State != "OPEN" {
			drop("it is " + strings.ToLower(pr.State))
			continue
		}
		if mk.listed == nil {
			// open but off the list: y would approve a PR not on screen
			out("not in the list")
			kept[len(kept)-1] = where + " (not in the list)" // no row to find it by
			continue
		}
		if model.ShaMoved(mk.at.sha, pr.HeadRefOid) {
			out(fmt.Sprintf("moved from %s to %s since you marked it — read it, then m it again", model.ShortSHA(mk.at.sha), model.ShortSHA(pr.HeadRefOid)))
			continue
		}
		if mk.at.retargeted(pr) {
			// the same head on another base is another diff
			out(fmt.Sprintf("retargeted from %s to %s since you marked it — read it, then m it again", mk.at.base, pr.BaseRefName))
			continue
		}
		if why := app.markRefusal(pr); why != "" {
			out(why)
			continue
		}
		item, owner, why := m.wf.SetItem(app, pr, mk.listed)
		if why == workflow.AlreadyApproved {
			drop(why) // nothing left to post on it
			continue
		}
		if why != "" {
			out(why)
			continue
		}
		if owner == nil && app.IApproved(pr) {
			drop(workflow.AlreadyApproved)
			continue
		}
		members = append(members, setMember{id: mk.id, where: where, pr: pr, item: item, owner: owner})
	}
	if len(members) == 0 {
		msg := "nothing approved — every marked PR is left out: " + strings.Join(left, "; ")
		if len(kept) > 0 {
			msg += "; Esc twice clears the marks"
		}
		app.Notice(msg)
		return
	}
	for _, s := range members {
		if s.item.Command != "" {
			// the bot accepts the command only from an approver
			if !workflow.PostGuard(app, s.item.What) {
				return
			}
			break
		}
	}
	var q strings.Builder
	if len(members) == 1 {
		fmt.Fprintf(&q, "approve %s as %s?\n", members[0].where, m.me)
	} else {
		fmt.Fprintf(&q, "approve these %d as %s?\n", len(members), m.me)
	}
	for i, s := range members {
		fmt.Fprintf(&q, "  %d. %s at %s — %s\n", i+1, s.where, model.ShortSHA(s.pr.HeadRefOid), s.desc())
	}
	for _, l := range left {
		fmt.Fprintf(&q, "  left out: %s\n", l)
	}
	q.WriteString("Each review is pinned to the head shown.")
	// every member must be on screen when y is pressed: the confirm
	// keeps the question's last lines when it is too tall
	if rows, room := setQuestionRows(q.String(), app.Width()), app.Height()-4; rows > room {
		app.Notice(fmt.Sprintf("%d marked PRs don't fit on one screen to confirm (%d rows, %d free) — unmark some, or make the window taller", len(members)+len(left), rows, room))
		return
	}
	for _, s := range members {
		if s.item.Command == "" {
			workflow.PrimeHead(app, s.pr) // pinned: its head is read while the question is
		}
	}
	if yes, withdrawn := app.ConfirmWhole(q.String()); !yes {
		for _, s := range members {
			workflow.ForgetHead(s.pr)
		}
		if withdrawn {
			app.Notice(fmt.Sprintf("set approve withdrawn: the window got too small to show every marked PR — nothing was posted; make it taller, then %s asks again", keymap.S(keymap.Approve)))
		} else {
			app.Notice("set approve canceled")
		}
		return
	}
	// a review is pinned to its head, not its base: read every member's
	// base again now that y is in, and leave out one retargeted meanwhile
	bases := m.readBases(members)
	// done: approved whole; notes: a member posted half (its command,
	// not its review) or not at all, and why
	var done, notes []string
	stop := func(i int, what string) {
		var rest []string
		for _, s := range members[i+1:] {
			rest = append(rest, s.where)
			workflow.ForgetHead(s.pr)
		}
		msg := fmt.Sprintf("approved %d of %d", len(done), len(members))
		if len(done) > 0 {
			msg += " (" + strings.Join(done, ", ") + ")"
		}
		msg += "; " + what
		if len(notes) > 0 {
			msg += "; " + strings.Join(notes, "; ")
		}
		if len(rest) > 0 {
			msg += "; not posted: " + strings.Join(rest, ", ") + " — still marked, " + keymap.S(keymap.Approve) + " tries them again"
		}
		app.Fail(msg)
		app.Refresh(true)
	}
	for i, s := range members {
		if b := bases[i]; b != "" && s.pr.BaseRefName != "" && b != s.pr.BaseRefName {
			workflow.ForgetHead(s.pr)
			notes = append(notes, fmt.Sprintf("%s not posted: retargeted from %s to %s while you confirmed — still marked; read it, then m it again", s.where, s.pr.BaseRefName, b))
			continue
		}
		what := "approval"
		if s.item.Command != "" {
			what = s.item.What
		}
		// a command is not pinned to a commit: its head is read after the
		// answer, and a read that fails refuses (as for /release-now)
		still := workflow.HeadStill
		if s.item.Command != "" {
			still = workflow.HeadStillForCommand
		}
		if !still(app, s.pr, what) {
			stop(i, s.where+"'s head moved or couldn't be read, nothing posted on it")
			return
		}
		if s.item.Command != "" {
			if _, unsure, err := workflow.Post(app, s.pr.Repo, s.pr.Number, s.item.Command); err != nil {
				if unsure {
					stop(i, fmt.Sprintf("%s on %s may have posted (%s) — check its thread before posting it again", what, s.where, err))
				} else {
					stop(i, fmt.Sprintf("%s on %s NOT posted: %s", what, s.where, err))
				}
				return
			}
			app.MarkApproved(s.pr)
			app.unmark(s.id)
			var rerr error
			if !s.item.Reviewed {
				rerr = m.gh.Approve(m.ctx, s.pr.Repo, s.pr.Number, "", s.pr.HeadRefOid)
			}
			s.owner.SetPosted(app, s.pr, s.item, rerr)
			if rerr != nil {
				notes = append(notes, fmt.Sprintf("%s: %s posted, but its review approval failed (%s) — %s on it offers the review again", s.where, what, rerr, keymap.S(keymap.Approve)))
				continue
			}
			done = append(done, s.where)
			continue
		}
		if err := m.gh.Approve(m.ctx, s.pr.Repo, s.pr.Number, "", s.pr.HeadRefOid); err != nil {
			stop(i, fmt.Sprintf("review approval of %s failed: %s", s.where, err))
			return
		}
		app.MarkApproved(s.pr)
		app.unmark(s.id)
		done = append(done, s.where)
	}
	msg := fmt.Sprintf("approved %d as %s: %s", len(done), m.me, strings.Join(done, ", "))
	if len(done) < len(members) {
		msg = fmt.Sprintf("approved %d of %d as %s", len(done), len(members), m.me)
		if len(done) > 0 {
			msg += ": " + strings.Join(done, ", ")
		}
	}
	if len(kept) > 0 {
		msg += "; still marked: " + strings.Join(kept, ", ")
	}
	if len(notes) > 0 {
		msg += "; " + strings.Join(notes, "; ")
		app.Notice(msg)
	} else {
		app.OK(msg)
	}
	if len(done) > 0 {
		app.Celebrate(len(done) > 1) // only for whole approvals
	}
	app.Refresh(true)
}

// readBases reads each member's base again, all at once ("" where the
// read failed: a base that can't be read can't be told moved).
func (m *Model) readBases(members []setMember) []string {
	out := make([]string, len(members))
	var wg sync.WaitGroup
	for i, s := range members {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if pr, err := m.gh.PRDetail(m.ctx, s.pr.Repo, s.pr.Number); err == nil && pr != nil {
				out[i] = pr.BaseRefName
			}
		}()
	}
	wg.Wait()
	return out
}

// withdrawClipped withdraws a set's confirm that the layout no longer
// fits (lock held), and says whether it did: the confirm keeps the
// question's last lines, and y must never approve a member scrolled off
// its top.
func (m *Model) withdrawClipped() bool {
	cf, ok := m.modal.(*widgets.Confirm)
	if !ok || !cf.Whole || setQuestionRows(cf.Question, m.layoutW()) <= m.layoutH()-4 {
		return false
	}
	cf.Withdraw()
	if m.modalDone != nil {
		close(m.modalDone)
	}
	m.modal, m.modalDone = nil, nil
	return true
}

// setQuestionRows is how many rows the confirm draws q in at width w
// (widgets.BlockTop's wrap), plus its answer line.
func setQuestionRows(q string, w int) int {
	width := max(10, w-3)
	rows := 1
	for _, para := range strings.Split(q, "\n") {
		rows += max(1, len(widgets.Wrap(para, width)))
	}
	return rows
}
