package ui

import (
	"fmt"
	"os/exec"

	tea "charm.land/bubbletea/v2"

	"github.com/solcyber/gh-dillodash/internal/external"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/widgets"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// The action goroutine asks the UI loop for things through messages and
// waits on channels: a modal (confirm / prompt / pick), a redraw, or
// running an external program with the terminal released.

type showModalMsg struct {
	modal widgets.Modal
	done  chan struct{}
}

type redrawMsg struct{}

type execMsg struct {
	cmd  *exec.Cmd
	done chan error
	hold bool // wait for Enter before the dashboard comes back (a pager that prints)
}

type execDoneMsg struct {
	done chan error
	err  error
}

// actionDoneMsg ends an action; panic is set when it panicked.
type actionDoneMsg struct{ panic string }

// runAction starts fn on the action goroutine; one at a time.
func (m *Model) runAction(fn func()) {
	if m.action {
		return
	}
	m.action = true
	m.actionRow = ""
	m.actionHeld, m.actionRead, m.actionLeft = false, false, false
	if row, ok := m.Selected(); ok && m.view == ViewList {
		m.actionRow = identKey(row.Ident())
		// a row with no identity at all has no item to hold to
		m.actionAt, m.actionHeld = m.anchor()
		m.actionHeld = m.actionHeld && row.Ident() != model.Ident{}
		m.actionPressed = row
	}
	// only a re-read this action sets off may outlive its end (settle)
	m.dcache.reread = 0
	go func() {
		// a panic in an action (any workflow's key handler runs here)
		// must not kill the process outside Bubble Tea: that leaves the
		// terminal in raw mode on the alt screen
		msg := actionDoneMsg{}
		defer func() {
			if r := recover(); r != nil {
				msg.panic = fmt.Sprintf("that action failed inside dillodash (%v) — nothing after the failure was sent; please report it", r)
			}
			m.send(msg)
		}()
		fn()
	}()
}

// show blocks the action goroutine until the modal finishes.
func (m *Model) show(modal widgets.Modal) {
	done := make(chan struct{})
	if m.prog == nil && m.sendFn == nil {
		// no program and no test harness: nobody can answer
		close(done)
		return
	}
	m.send(showModalMsg{modal, done})
	<-done
}

// Confirm asks a y/N question (blocks the action goroutine).
func (m *Model) Confirm(question string) bool {
	if m.tp != nil && m.tp.Confirm != nil {
		return m.tp.Confirm(question)
	}
	c := widgets.NewConfirm(question)
	m.show(c)
	return c.Result()
}

// ConfirmWhole asks a question y answers for every line of (a set's
// members): a resize that no longer fits it withdraws it, and withdrawn
// says so.
func (m *Model) ConfirmWhole(question string) (yes, withdrawn bool) {
	if m.tp != nil && m.tp.Confirm != nil {
		return m.tp.Confirm(question), false
	}
	c := widgets.NewConfirm(question)
	c.Whole = true
	m.show(c)
	return c.Result(), c.Withdrawn()
}

// Prompt reads a line; ok is false on Esc. OnChange runs on the UI
// goroutine with the lock held (a live filter re-filters the rows).
func (m *Model) Prompt(prompt string, opts workflow.PromptOpts) (string, bool) {
	if m.tp != nil && m.tp.Prompt != nil {
		return m.tp.Prompt(prompt, opts)
	}
	p := widgets.NewPrompt(prompt, opts.Initial)
	p.OnChange = opts.OnChange
	p.MinLen = opts.MinLen
	p.Forbid = opts.Forbid
	p.Hazard = opts.MinLen > 0
	m.show(p)
	return p.Result()
}

// Pick shows a menu; -1 on Esc.
func (m *Model) Pick(title string, labels []string) int {
	if m.tp != nil && m.tp.Pick != nil {
		return m.tp.Pick(title, labels)
	}
	p := widgets.NewPick(title, labels, "menu")
	m.show(p)
	return p.Result()
}

// redraw asks for a frame now (ahead of a blocking fetch).
func (m *Model) redraw() { m.send(redrawMsg{}) }

// send delivers a message to the UI loop: the program, or a test's hook.
func (m *Model) send(msg tea.Msg) {
	if m.sendFn != nil {
		m.sendFn(msg)
		return
	}
	if m.prog != nil {
		m.prog.Send(msg)
	}
}

// RunExternal runs a program on the terminal, the TUI suspended, and
// returns its error (blocks the action goroutine).
func (m *Model) RunExternal(argv []string) error {
	if len(argv) == 0 {
		return exec.ErrNotFound
	}
	if m.tp != nil && m.tp.RunExternal != nil {
		return m.tp.RunExternal(argv)
	}
	done := make(chan error, 1)
	cmd := exec.Command(argv[0], argv[1:]...)
	if m.prog == nil && m.sendFn == nil {
		return cmd.Run()
	}
	m.send(execMsg{cmd: cmd, done: done})
	return <-done
}

// RunPager runs a pager on a file like RunExternal, but a pager that
// prints and exits (GH_PAGER=cat) is held on Enter: the next frame would
// paint over what it printed before it was read.
func (m *Model) RunPager(argv []string) error {
	if len(argv) == 0 || m.tp != nil && m.tp.RunExternal != nil || m.prog == nil && m.sendFn == nil {
		return m.RunExternal(argv)
	}
	done := make(chan error, 1)
	m.send(execMsg{cmd: exec.Command(argv[0], argv[1:]...), done: done, hold: external.PagerPrints(argv)})
	return <-done
}

// handleExec returns the Bubble Tea command that runs the process.
func (m *Model) handleExec(msg execMsg) tea.Cmd {
	cb := func(err error) tea.Msg { return execDoneMsg{msg.done, err} }
	if msg.hold {
		return tea.Exec(&external.HoldForEnter{Cmd: msg.cmd}, cb)
	}
	return tea.ExecProcess(msg.cmd, cb)
}

// openURL starts a browser on url and reports whether one started.
// Tests script it; nothing in the ui tests may reach the real browser.
func (m *Model) openURL(url string) bool {
	if m.tp != nil && m.tp.OpenURL != nil {
		return m.tp.OpenURL(url)
	}
	return external.OpenURL(url)
}

// copy puts s on the clipboard and returns where it went ("" when nowhere).
func (m *Model) copy(s string) string {
	if m.tp != nil && m.tp.Copy != nil {
		return m.tp.Copy(s)
	}
	return external.CopyToClipboard(s)
}

// testPrompter scripts the answers in tests, and stands in for the
// programs a key would otherwise start on the developer's machine (the
// browser, the clipboard, $PAGER): a test harness fills every field.
type testPrompter struct {
	Confirm     func(q string) bool
	Prompt      func(p string, o workflow.PromptOpts) (string, bool)
	Pick        func(title string, labels []string) int
	RunExternal func(argv []string) error
	OpenURL     func(url string) bool
	Copy        func(s string) (where string)
}
