package terraformapprove

import (
	"fmt"
	"strings"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// SetItem is what a set approve posts on pr (workflow.SetApprover): the
// plain command, exactly as A posts it on that plan when nothing is
// asked. Only a plan that needs no question joins a set: one live plan,
// nothing destroyed, preflight passed, no conflict, nothing posted on it
// yet, and a window case a plain command handles (a disruptive plan
// queues for the window; a disruptive ceremony runs only inside its own
// window, a reserved stack only outside the reserved span). Everything
// else is left out, with why, to be approved alone. A PR with no plan
// digest is not this workflow's: the core gives it a review alone.
func (w *Workflow) SetItem(app workflow.App, pr, listed *model.PR) (workflow.SetItem, bool, string) {
	cfg := w.cfg
	allPlans := w.candidates(pr)
	if len(allPlans) == 0 {
		return workflow.SetItem{}, false, ""
	}
	cmd := cfg.ApproveCommand
	alone := func(why string) (workflow.SetItem, bool, string) {
		return workflow.SetItem{}, true, why + " — approve it alone"
	}
	if w.owesReview(pr, app.Me()) {
		return alone("the review after your earlier " + cmd + " failed")
	}
	reviewed := workflow.IApproved(app, pr)
	var cands []Candidate
	applied := false
	for _, c := range allPlans {
		switch {
		case c.State == StateLive && !c.Applied:
			cands = append(cands, c)
		case c.State == StateLive && c.Applied:
			applied = true
		}
	}
	if len(cands) == 0 {
		switch {
		case reviewed:
			return workflow.SetItem{}, true, "already approved by you for this head"
		case applied:
			// applied and still open: the review is what it needs to merge
			return workflow.SetItem{What: cmd, Note: "already applied: the review lets it merge"}, true, ""
		}
		return alone("no live plan")
	}
	if why := w.conflictRefusal(pr); why != "" {
		return workflow.SetItem{}, true, why
	}
	if why := w.preflightRefusal(app, pr, listed); why != "" {
		return workflow.SetItem{}, true, why
	}
	if len(cands) > 1 {
		return alone(fmt.Sprintf("%d live plans to choose from", len(cands)))
	}
	cand := cands[0]
	switch {
	case cand.Outcome != "" && DeadEnd(cand.Retry):
		return workflow.SetItem{}, true, fmt.Sprintf("the last attempt reads: %s; next: %s", cand.Outcome, cand.Next)
	case cand.Outcome != "":
		return alone("the last attempt reads: " + cand.Outcome)
	case cand.Queue != "" && !cand.QueueVoid:
		return workflow.SetItem{}, true, cand.Queue + " already"
	case cand.Queue != "":
		return alone(cand.Queue + ", and that approve no longer stands")
	case cand.Approved:
		return workflow.SetItem{}, true, "an " + cmd + " is already posted on it"
	case cand.Destroys == nil:
		return alone("its destroy count can't be read from the digest")
	case *cand.Destroys > 0:
		return alone(fmt.Sprintf("it destroys %d", *cand.Destroys))
	}

	now := app.Now()
	verdict, hasVerdict := PlanVerdicts(pr, digestBot(cfg))[cand.PlanID]
	disruptive := hasVerdict && IsDisruptive(verdict)
	if hasVerdict && verdict.Unclassified && !cand.Ceremony && w.window != nil {
		// as A reads it: a failed classification is disruptive and not
		// revertible
		verdict = Verdict{Verdict: UnclassifiedVerdict + " (fail-safe: disruptive · NOT revertible)", Unclassified: true}
		disruptive = true
	}
	var note string
	switch {
	case cand.Ceremony && disruptive && cfg.CeremonyWindow == nil:
		note = "disruptive ceremony — the dispatcher decides when it runs"
	case cand.Ceremony && disruptive && w.inCeremonyWindow(now):
		note = "disruptive ceremony, inside its window: runs now"
	case cand.Ceremony && disruptive:
		cw := cfg.CeremonyWindow
		return alone("a disruptive ceremony outside " + cw.Local().Span(cw.From, cw.To))
	case !cand.Ceremony && disruptive && !verdict.Shadow && w.window != nil:
		note = fmt.Sprintf("%s — queues for %s %s window", verdict.Verdict, w.queueNightPhrase(now), w.window.Local().T(w.window.Start))
		if strings.Contains(strings.ToLower(verdict.Verdict), "not revertible") {
			note += fmt.Sprintf(", on a night someone attends (%s)", w.window.AttendCommand)
		}
	case !cand.Ceremony && !disruptive && w.window != nil && w.window.Reserved.Covers(w.window.Local(), now, cand.Stack):
		r := w.window.Reserved
		return alone(fmt.Sprintf("%s is reserved for the window until %s", cand.Stack, r.To))
	case hasVerdict && verdict.Unclassified:
		note = UnclassifiedVerdict + " — the dispatcher classifies again (fail-safe: an attended night)"
	case disruptive && !verdict.Shadow:
		note = verdict.Verdict + " — the dispatcher may queue it for the window"
	default:
		note = "applies at once: " + appliesWhat(cand)
	}
	body := cmd + " " + cand.PlanID
	if !CommandRE(cfg).MatchString(body) {
		return workflow.SetItem{}, true, fmt.Sprintf("%q does not match the validator's grammar", body)
	}
	return workflow.SetItem{Command: body, What: cmd, Note: note, Reviewed: reviewed}, true, ""
}

// SetPosted keeps A's bookkeeping after a set posted pr's command: a
// review that failed after it, for any reason, is offered again by A
// (the set's status says so, and the approver is not watching each
// post the way A's own status is read).
func (w *Workflow) SetPosted(app workflow.App, pr *model.PR, item workflow.SetItem, reviewErr error) {
	if reviewErr != nil {
		w.noteReviewOwed(pr)
	}
}
