package ui

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/solcyber/gh-dillodash/internal/clock"
	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// The X key: run a workflow the config lists under [[workflows.dispatch]]
// (workflow_dispatch on a file, or a repository_dispatch event), with its
// inputs asked one by one and the exact request shown before it is sent.
// Nothing that is not listed can be dispatched from here.

// hasDispatches gates X in the bar.
func (m *Model) hasDispatches() bool { return len(m.cfg.Dispatches) > 0 }

// dispatchFollowFor is how long X follows the run it started; the poll
// runs every dispatchPollEvery.
var (
	dispatchFindFor   = 90 * time.Second
	dispatchFollowFor = 45 * time.Minute
	dispatchPollEvery = 10 * time.Second
	// dispatchLookBack is how far back the follower reads runs (the ones
	// there before the dispatch are skipped by id); dispatchNarrow is the
	// window when the runs already there could not be read.
	dispatchLookBack = 10 * time.Minute
	dispatchNarrow   = 30 * time.Second
	// dispatchWait is the follower's pause between looks (time.After);
	// a test swaps it for a channel it sends on, to step the follower one
	// look at a time.
	dispatchWait = time.After
)

// dispatchLabel is an entry's line in the menu.
func dispatchLabel(d config.DispatchConfig) string {
	if d.Kind() == "event" {
		return fmt.Sprintf("%s — event %s on %s", d.Name, d.Event, d.Repo)
	}
	return fmt.Sprintf("%s — %s@%s in %s", d.Name, d.Workflow, d.Ref, d.Repo)
}

// askInput reads one input: a menu for a choice or a boolean (the
// default first), a line otherwise; ok false on Esc.
func askInput(app *lockedApp, d config.DispatchConfig, in config.DispatchInput) (string, bool) {
	what := in.Name
	if in.Description != "" {
		what += " (" + in.Description + ")"
	}
	switch in.Type {
	case "choice", "boolean":
		opts := in.Options
		if in.Type == "boolean" {
			opts = []string{"true", "false"}
		}
		// the default first, so enter takes it
		ordered := make([]string, 0, len(opts))
		if in.Default != "" {
			ordered = append(ordered, in.Default)
		}
		for _, o := range opts {
			if o != in.Default {
				ordered = append(ordered, o)
			}
		}
		i := app.Pick(fmt.Sprintf("%s: %s", d.Name, what), ordered)
		if i < 0 || i >= len(ordered) {
			return "", false
		}
		return ordered[i], true
	}
	req := ""
	if in.Required {
		req = ", required"
	}
	return app.Prompt(fmt.Sprintf("%s: %s (%s%s; Esc cancels):", d.Name, what, in.Type, req), workflow.PromptOpts{Initial: in.Default})
}

// doDispatch is the X key.
func (m *Model) doDispatch(app *lockedApp) {
	list := m.cfg.Dispatches
	if len(list) == 0 {
		app.Notice("X runs the workflows the config lists under [[workflows.dispatch]]; none is listed")
		return
	}
	labels := make([]string, len(list))
	for i, d := range list {
		labels[i] = dispatchLabel(d)
	}
	i := app.Pick("run which workflow?", labels)
	if i < 0 || i >= len(list) {
		app.Notice("canceled")
		return
	}
	d := list[i]
	if m.writeRefused(app, d.Repo, d.Name) {
		return
	}
	typed := d.Kind() == "event" // an event payload keeps booleans and numbers typed
	values := map[string]any{}
	for _, in := range d.Inputs {
		s, ok := askInput(app, d, in)
		if !ok {
			app.Notice("canceled")
			return
		}
		if strings.TrimSpace(s) == "" && !in.Required {
			continue // GitHub takes the workflow's own default
		}
		v, err := in.Value(s, typed)
		if err != nil {
			app.Fail("not dispatched: " + err.Error())
			return
		}
		values[in.Name] = v
	}
	var req string
	if d.Kind() == "event" {
		b, _ := json.Marshal(map[string]any{"event_type": d.Event, "client_payload": values})
		req = fmt.Sprintf("POST repos/%s/dispatches %s", d.Repo, b)
	} else {
		b, _ := json.Marshal(map[string]any{"ref": d.Ref, "inputs": values})
		req = fmt.Sprintf("POST repos/%s/actions/workflows/%s/dispatches %s", d.Repo, d.Workflow, b)
	}
	q := req
	if d.Confirm != "" {
		q += "\n" + d.Confirm
	}
	workflow.WarmMembership(app)
	// the follower looks from a while back and skips the runs that were
	// there before this dispatch: the local clock may be off from
	// GitHub's by more than a few seconds, and a run started a minute ago
	// by the same login is not this one. The runs already there are read
	// while the confirm is up; if that read fails, the follower falls
	// back to a narrow window.
	since := app.Now().Add(-dispatchLookBack)
	var snap chan map[int64]bool
	if d.Kind() != "event" {
		snap = make(chan map[int64]bool, 1)
		go func() {
			defer func() {
				if recover() != nil {
					snap <- nil
				}
			}()
			runs, err := m.gh.WorkflowFileRuns(ghapi.WithSource(m.ctx, "dispatch-follow"), d.Repo, d.Workflow, "workflow_dispatch", since)
			if err != nil {
				snap <- nil
				return
			}
			ids := map[int64]bool{}
			for _, r := range runs {
				ids[r.ID] = true
			}
			snap <- ids
		}()
	}
	if !app.Confirm(fmt.Sprintf("%s\nsend that as %s?", q, m.me)) {
		app.Notice("canceled")
		return
	}
	if !workflow.PostGuard(app, d.Name) {
		return
	}
	app.Flash(fmt.Sprintf("sending %s...", d.Name))
	var before map[int64]bool
	if snap != nil {
		// the snapshot must be taken before the dispatch, or it could
		// hold the dispatch's own run
		if before = <-snap; before == nil {
			since = app.Now().Add(-dispatchNarrow)
		}
	}
	var err error
	if d.Kind() == "event" {
		err = m.gh.Dispatch(m.ctx, d.Repo, d.Event, values)
	} else {
		err = m.gh.DispatchWorkflow(m.ctx, d.Repo, d.Workflow, d.Ref, values)
	}
	if err != nil && ghapi.Ambiguous(err) {
		// it may have landed (a timeout after the request went out):
		// "NOT dispatched" would invite a second run of the same thing
		if d.Kind() == "event" {
			app.Fail(fmt.Sprintf("%s may have fired (%s) — check %s's Actions before sending it again", d.Name, err, d.Repo))
			app.RefreshSoon(30 * time.Second)
			return
		}
		app.Fail(fmt.Sprintf("%s may have been dispatched (%s) — looking for its run; don't send it again until this says", d.Name, err))
		m.goBackground(func() { m.followDispatch(d, since, before) })
		return
	}
	if err != nil {
		perm := "Actions: Read and write"
		if d.Kind() == "event" {
			perm = "Contents: Read and write"
		}
		hint := ""
		if strings.Contains(err.Error(), "403") || strings.Contains(err.Error(), "not accessible") {
			hint = " — your token needs " + perm + " on " + d.Repo.Name
		}
		app.Fail(fmt.Sprintf("%s NOT dispatched: %s%s", d.Name, err, hint))
		return
	}
	if d.Kind() == "event" {
		app.OK(fmt.Sprintf("fired %s on %s (%s)", d.Event, d.Repo, d.Name))
		app.RefreshSoon(30 * time.Second)
		return
	}
	app.OK(fmt.Sprintf("dispatched %s on %s@%s — looking for its run...", d.Workflow, d.Repo, d.Ref))
	m.goBackground(func() { m.followDispatch(d, since, before) })
}

// followDispatch finds the run a dispatch started (the newest
// workflow_dispatch run of the file by the viewer since the dispatch)
// and says on the status line how it goes, until it completes. It
// outlives the action that started it, so it speaks aside: never over a
// later action's spinner (a state it could not say is said at the next
// look) and never about that action's row.
func (m *Model) followDispatch(d config.DispatchConfig, since time.Time, before map[int64]bool) {
	defer func() { _ = recover() }() // a broken follow never takes the dashboard down
	var run *model.WorkflowRun
	deadline := clock.Now().Add(dispatchFindFor)
	followCtx := ghapi.WithSource(m.ctx, "dispatch-follow")
	last := ""
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-dispatchWait(dispatchPollEvery / 2):
		}
		if run == nil {
			runs, err := m.gh.WorkflowFileRuns(followCtx, d.Repo, d.Workflow, "workflow_dispatch", since)
			if err == nil {
				for i := range runs {
					r := runs[i]
					if before[r.ID] {
						continue // there before the dispatch
					}
					if strings.EqualFold(r.Actor.Login, m.me) && (run == nil || r.CreatedAt.After(run.CreatedAt)) {
						run = &r
					}
				}
			}
			if run == nil {
				if clock.Now().After(deadline) {
					m.asideWait("warn", fmt.Sprintf("%s: no run showed within %s — check %s's Actions", d.Name, dispatchFindFor, d.Repo))
					return
				}
				continue
			}
			deadline = clock.Now().Add(dispatchFollowFor)
		} else {
			runs, err := m.gh.WorkflowFileRuns(followCtx, d.Repo, d.Workflow, "workflow_dispatch", since)
			if err == nil {
				for i := range runs {
					if runs[i].ID == run.ID {
						r := runs[i]
						run = &r
					}
				}
			}
		}
		state := runState(*run)
		msg := fmt.Sprintf("%s: run %d %s", d.Name, run.ID, state)
		kind := "info"
		switch {
		case run.Status == "completed" && run.Conclusion == "success":
			kind = "ok"
		case run.Status == "completed":
			kind = "fail"
		}
		if run.Status == "completed" {
			if state != last {
				m.asideWait(kind, msg) // the end is said, once the line is free
			}
			return
		}
		if state != last && m.sayAside(kind, msg) {
			last = state
		}
		if clock.Now().After(deadline) {
			return
		}
		select {
		case <-m.ctx.Done():
			return
		case <-dispatchWait(dispatchPollEvery):
		}
	}
}

// sayAside is aside from the follower's goroutine, with a redraw.
func (m *Model) sayAside(kind, msg string) bool {
	m.mu.Lock()
	said := m.aside(kind, msg)
	m.mu.Unlock()
	if said {
		m.redraw()
	}
	return said
}

// asideWaitMax is the longest a background message waits for the line.
const asideWaitMax = 10 * time.Minute

// goBackground runs f on a goroutine that may outlive the action that
// started it; tests wait for these before their globals change back.
func (m *Model) goBackground(f func()) {
	m.bg.Add(1)
	go func() {
		defer m.bg.Done()
		f()
	}()
}

// asideWait says msg aside as soon as the line is free (no spinner, no
// error up, no toast being read), or after asideWaitMax whatever holds it:
// a run's end is never lost to an error nobody dismissed.
func (m *Model) asideWait(kind, msg string) {
	give := clock.Now().Add(asideWaitMax)
	for !m.sayAside(kind, msg) {
		if clock.Now().After(give) {
			m.mu.Lock()
			m.errText = "" // read or not, it has had its time
			m.aside(kind, msg)
			m.mu.Unlock()
			m.redraw()
			return
		}
		select {
		case <-m.ctx.Done():
			return
		case <-dispatchWait(dispatchPollEvery / 2):
		}
	}
}
