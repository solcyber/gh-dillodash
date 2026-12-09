package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/external"
	"github.com/solcyber/gh-dillodash/internal/fx"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// Model implements workflow.App WITHOUT locking: Update and View hold the
// lock and call workflow hooks with the model itself. The action goroutine
// gets a lockedApp, which takes the lock around every call.
//
// The Bubble Tea message channel is unbuffered and read by the goroutine
// that runs Update, so nothing that runs on it may send a message and
// wait (a modal, an external program, even a redraw): the Model variants
// of those either do nothing (Flash's redraw: a frame is coming anyway)
// or hand the work to the action goroutine (OpenDetail). The Prompter
// methods below are the action goroutine's and block; a hook that runs
// under the lock must not call them.

var _ workflow.App = (*Model)(nil)
var _ workflow.App = (*lockedApp)(nil)

func (m *Model) OK(msg string)       { m.ok(msg) }
func (m *Model) Notice(msg string)   { m.notice(msg) }
func (m *Model) Next(msg string)     { m.next(msg) }
func (m *Model) Fail(msg string)     { m.fail(msg) }
func (m *Model) Status(msg string)   { m.setStatus(msg) }
func (m *Model) Celebrate(big bool)  { m.celebrate(big) }
func (m *Model) Launch()             { m.launch() }
func (m *Model) GH() ghapi.Client    { return m.gh }
func (m *Model) Me() string          { return m.me }
func (m *Model) Repos() []model.Repo { return m.repos }
func (m *Model) MultiRepo() bool     { return m.multi }
func (m *Model) Config() *config.Config {
	return m.cfg
}
func (m *Model) Now() time.Time           { return clock.Now() }
func (m *Model) Context() context.Context { return m.ctx }
func (m *Model) Width() int               { return m.layoutW() }
func (m *Model) Height() int              { return m.layoutH() }
func (m *Model) Fx() *fx.Fx               { return m.fx }
func (m *Model) State(name string) any    { return m.wfState[name] }
func (m *Model) SetState(name string, s any) {
	m.wfState[name] = s
}
func (m *Model) AllPRs() []*model.PR             { return m.allPRs }
func (m *Model) Issues() []*model.Issue          { return m.issues }
func (m *Model) LocalApproved(pr *model.PR) bool { return m.localApproved(pr) }

// MarkApproved marks the row "approved by me" instantly, before the
// server confirms it, but only while the head is unchanged.
func (m *Model) MarkApproved(pr *model.PR) {
	m.approvedByMe[pr.Ident()] = pr.HeadRefOid
	m.detailVer++
}

// UnmarkApproved forgets the instant "approved by me" mark.
func (m *Model) UnmarkApproved(pr *model.PR) {
	delete(m.approvedByMe, pr.Ident())
	m.detailVer++
}
func (m *Model) Detail() any             { return m.detail }
func (m *Model) DetailListed() *model.PR { return m.detailListed }
func (m *Model) StaleFor(action string) string {
	return m.upd.Gate(action)
}
func (m *Model) RestartInto() string {
	if m.upd.Pending() {
		return m.upd.Installed
	}
	return ""
}
func (m *Model) RestartAfterAction()  { m.restartQueued = true }
func (m *Model) CurrentView() string  { return m.view }
func (m *Model) Rows() []workflow.Row { return m.rows }
func (m *Model) Refresh(again bool)   { m.refresh(again) }
func (m *Model) BumpDetail()          { m.detailVer++ }
func (m *Model) Selected() (workflow.Row, bool) {
	if m.selected >= 0 && m.selected < len(m.rows) && m.rows[m.selected].Kind != "header" {
		return m.rows[m.selected], true
	}
	return workflow.Row{}, false
}

// RefreshSoon pulls the next refresh in to at most d from now.
func (m *Model) RefreshSoon(d time.Duration) {
	d = m.soonEvery(d) // nobody watching, or the budget low: later
	if t := fx.Now() + d.Seconds(); t < m.nextRefreshAt {
		m.nextRefreshAt = t
		m.pulledIn = true
	}
}

// Flash puts a spinner message on the status row (lock held: the frame
// in progress shows it, so no redraw is requested).
func (m *Model) Flash(msg string) {
	m.status = msg
	m.statusKind = "spin"
	m.statusAt = fx.Now()
}

// EditInEditor runs $EDITOR seeded with text (action goroutine).
func (m *Model) EditInEditor(seed string) (string, bool, error) {
	return external.EditInTemp(seed, m.RunExternal)
}

// OpenDetail opens an item's detail view. Called with the lock held (a
// RowKind.Open hook), it starts the fetch on the action goroutine; the
// lockedApp variant runs it inline.
func (m *Model) OpenDetail(repo model.Repo, number int, kind string, listed any) {
	var lp *model.PR
	if p, ok := listed.(*model.PR); ok {
		lp = p
	}
	m.openItem(repo, number, kind, lp)
}

// lockedApp is the action goroutine's view of the model. pin, when set,
// is the selection as one read took it (pinned).
type lockedApp struct {
	m   *Model
	pin *pinnedRow
}

type pinnedRow struct {
	row workflow.Row
	ok  bool
}

// pinned is app with the selection read once: a refresh landing midway
// may move the cursor, and an action that reads the row in several steps
// (its own, then a workflow's) must not act on two items.
func (a *lockedApp) pinned() *lockedApp {
	if a.pin != nil {
		return a
	}
	row, ok := a.Selected()
	return &lockedApp{m: a.m, pin: &pinnedRow{row, ok}}
}

func (a *lockedApp) lock() func() {
	a.m.mu.Lock()
	return a.m.mu.Unlock
}

// An action refused because its row left the list (actionSelected) says
// only that: its own words after it ("select a row", "canceled") would
// hide why nothing was done, and it asks nothing.
func (a *lockedApp) say(fn func(string), msg string) {
	defer a.lock()()
	if !a.m.refused() {
		fn(msg)
	}
}

func (a *lockedApp) OK(msg string)      { a.say(a.m.ok, msg) }
func (a *lockedApp) Notice(msg string)  { a.say(a.m.notice, msg) }
func (a *lockedApp) Next(msg string)    { a.say(a.m.next, msg) }
func (a *lockedApp) Fail(msg string)    { a.say(a.m.fail, msg) }
func (a *lockedApp) Status(msg string)  { a.say(a.m.setStatus, msg) }
func (a *lockedApp) Celebrate(big bool) { defer a.lock()(); a.m.celebrate(big) }
func (a *lockedApp) Launch()            { defer a.lock()(); a.m.launch() }
func (a *lockedApp) Flash(msg string) {
	a.m.mu.Lock()
	if a.m.refused() {
		a.m.mu.Unlock()
		return
	}
	a.m.status = msg
	a.m.statusKind = "spin"
	a.m.statusAt = fx.Now()
	a.m.mu.Unlock()
	a.m.redraw()
}
func (a *lockedApp) GH() ghapi.Client            { return a.m.gh }
func (a *lockedApp) Me() string                  { return a.m.me }
func (a *lockedApp) Repos() []model.Repo         { return a.m.repos }
func (a *lockedApp) MultiRepo() bool             { return a.m.multi }
func (a *lockedApp) Config() *config.Config      { return a.m.cfg }
func (a *lockedApp) Now() time.Time              { return clock.Now() }
func (a *lockedApp) Context() context.Context    { return a.m.ctx }
func (a *lockedApp) Width() int                  { defer a.lock()(); return a.m.layoutW() }
func (a *lockedApp) Height() int                 { defer a.lock()(); return a.m.layoutH() }
func (a *lockedApp) Fx() *fx.Fx                  { return a.m.fx }
func (a *lockedApp) State(name string) any       { defer a.lock()(); return a.m.wfState[name] }
func (a *lockedApp) SetState(name string, s any) { defer a.lock()(); a.m.wfState[name] = s }
func (a *lockedApp) AllPRs() []*model.PR         { defer a.lock()(); return a.m.allPRs }
func (a *lockedApp) Issues() []*model.Issue      { defer a.lock()(); return a.m.issues }
func (a *lockedApp) LocalApproved(pr *model.PR) bool {
	defer a.lock()()
	return a.m.localApproved(pr)
}
func (a *lockedApp) MarkApproved(pr *model.PR)   { defer a.lock()(); a.m.MarkApproved(pr) }
func (a *lockedApp) UnmarkApproved(pr *model.PR) { defer a.lock()(); a.m.UnmarkApproved(pr) }

// IApproved reports whether I approved pr's current head (lock taken).
func (a *lockedApp) IApproved(pr *model.PR) bool { defer a.lock()(); return a.m.iApproved(pr) }
func (a *lockedApp) Detail() any                 { defer a.lock()(); return a.m.detail }
func (a *lockedApp) DetailListed() *model.PR     { defer a.lock()(); return a.m.detailListed }
func (a *lockedApp) StaleFor(action string) string {
	defer a.lock()()
	return a.m.upd.Gate(action)
}
func (a *lockedApp) RestartInto() string  { defer a.lock()(); return a.m.RestartInto() }
func (a *lockedApp) RestartAfterAction()  { defer a.lock()(); a.m.RestartAfterAction() }
func (a *lockedApp) CurrentView() string  { defer a.lock()(); return a.m.view }
func (a *lockedApp) Rows() []workflow.Row { defer a.lock()(); return a.m.rows }
func (a *lockedApp) Selected() (workflow.Row, bool) {
	if a.pin != nil {
		return a.pin.row, a.pin.ok
	}
	defer a.lock()()
	return a.m.actionSelected()
}

// refused: the action in flight found its row gone (lock held).
func (m *Model) refused() bool { return m.action && m.actionLeft }

// actionSelected is the selection as an action reads it (lock held): the
// row its key was pressed on. While the action runs the cursor holds to
// that item (held), so it is under the cursor, or listed as another kind
// or in another section. When a refresh dropped it, placeCursor showed a
// neighbor instead, and the neighbor is never the action's row.
//
// The first read is the row as it was at the key, so the action acts on
// what the screen showed: a PR pushed since refuses the action, as one
// that left the list does. A later read (after the action's own write)
// is the item as listed now, or no row when it is gone.
func (m *Model) actionSelected() (workflow.Row, bool) {
	row, ok := m.Selected()
	if !m.action || !m.actionHeld {
		return row, ok
	}
	first := !m.actionRead
	m.actionRead = true
	listed, found := row, ok && keyOf(row) == m.actionAt.key
	if !found {
		if i := m.resolve(m.actionAt, true); i >= 0 {
			listed, found = m.rows[i], true
		}
	}
	if !first {
		if !found {
			return workflow.Row{}, false
		}
		return listed, true
	}
	name := m.pressedName()
	if !found {
		m.refuse(name + " left the list — nothing done")
		return workflow.Row{}, false
	}
	was, _ := m.actionPressed.Item.(*model.PR)
	now, _ := listed.Item.(*model.PR)
	if was != nil && now != nil && model.ShaMoved(was.HeadRefOid, now.HeadRefOid) {
		m.refuse(fmt.Sprintf("%s moved from %s to %s since you pressed the key — nothing done; look again",
			name, model.ShortSHA(was.HeadRefOid), model.ShortSHA(now.HeadRefOid)))
		return workflow.Row{}, false
	}
	return m.actionPressed, true
}

// refuse ends the action in flight with msg (lock held): it asks and
// says nothing more.
func (m *Model) refuse(msg string) {
	m.notice(msg)
	m.actionLeft = true
}

// pressedName names the action's row the way the list does ("#103",
// "infra#103", a workflow row's own number); a row numbered by a hash or
// below zero is never named by that number.
func (m *Model) pressedName() string {
	if s := m.rowRef(m.actionPressed); s != "" {
		return s
	}
	if id := m.actionPressed.Ident(); id.Number > 0 {
		return m.where(id.Repo, id.Number)
	}
	if r := m.actionPressed.Ident().Repo; r.Name != "" {
		return "the " + r.Name + " row"
	}
	return "the row"
}
func (a *lockedApp) Refresh(again bool)          { defer a.lock()(); a.m.refresh(again) }
func (a *lockedApp) RefreshSoon(d time.Duration) { defer a.lock()(); a.m.RefreshSoon(d) }
func (a *lockedApp) BumpDetail()                 { defer a.lock()(); a.m.detailVer++ }
func (a *lockedApp) ReloadDetail()               { defer a.lock()(); a.m.reloadDetail() }
func (a *lockedApp) Confirm(q string) bool {
	if a.left() {
		return false
	}
	return a.m.Confirm(q)
}

// ConfirmWhole is Model.ConfirmWhole, for the action goroutine.
func (a *lockedApp) ConfirmWhole(q string) (yes, withdrawn bool) {
	if a.left() {
		return false, false
	}
	return a.m.ConfirmWhole(q)
}
func (a *lockedApp) Prompt(p string, o workflow.PromptOpts) (string, bool) {
	if a.left() {
		return "", false
	}
	return a.m.Prompt(p, o)
}
func (a *lockedApp) Pick(title string, labels []string) int {
	if a.left() {
		return -1
	}
	return a.m.Pick(title, labels)
}

// left: the action was refused, its row gone; it asks nothing more.
func (a *lockedApp) left() bool                      { defer a.lock()(); return a.m.refused() }
func (a *lockedApp) RunExternal(argv []string) error { return a.m.RunExternal(argv) }
func (a *lockedApp) EditInEditor(seed string) (string, bool, error) {
	return external.EditInTemp(seed, a.m.RunExternal)
}
func (a *lockedApp) OpenDetail(repo model.Repo, number int, kind string, listed any) {
	var lp *model.PR
	if p, ok := listed.(*model.PR); ok {
		lp = p
	}
	defer a.lock()()
	a.m.openItem(repo, number, kind, lp)
}
