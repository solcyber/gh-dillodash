package releasepr

import (
	"regexp"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestBlockedLineIsTheLineThatMatched: the flagged line is the one the
// expression matched, not an earlier line that quotes the same text.
func TestBlockedLineIsTheLineThatMatched(t *testing.T) {
	w, _ := newWF(t, true)
	w.cfg.BlockedLine = regexp.MustCompile(`(?m)^\*\*Release gate [0-9.]+: (BLOCKED|tracked)\*\*`)
	pr := approved(makeRelease(relOpts{}), "alice")
	pr.Body = "Today's cut. A line like **Release gate 2.1: BLOCKED** stops it.\n\n**Release gate 2.1: BLOCKED** · coverage has new misses\n"
	if line := w.blockedLine(pr); line != "Release gate 2.1: BLOCKED · coverage has new misses" {
		t.Errorf("blocked line %q", line)
	}
}

// TestNoGateLineIsBlocked: with required_line set, a release body with no
// matching line reads blocked, "no gate line", like a BLOCKED gate line:
// the row's chip, the turn, the NOW warning and the set all say so, and
// a waiver line does not clear it. A body with the gate line is not.
func TestNoGateLineIsBlocked(t *testing.T) {
	w, app := newWF(t, true)
	w.cfg.RequiredLine = regexp.MustCompile(`(?m)^\*\*Release gate [0-9.]+: `)
	w.cfg.BlockedLine = regexp.MustCompile(`(?m)^\*\*Release gate [0-9.]+: (BLOCKED|tracked)\*\*`)
	w.cfg.UnblockedLine = regexp.MustCompile(`(?m)^Release-Waiver: [A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[0-9]+[ \t]*$`)
	pr := approved(makeRelease(relOpts{}), "alice")
	pr.Body = "Today's cut.\n\nUnits: #880 #881\n\nRelease-Waiver: acme/web#12\n"
	if k := w.kindChipText(pr); k != "blocked" || w.kindChipStyle(pr, k) != "chip.fail" {
		t.Errorf("kind chip %q", k)
	}
	if tu := w.turn(app, pr); tu.Kind != workflow.TurnFailed || tu.What != "blocked: no gate line" || tu.Verb == "" {
		t.Errorf("turn %+v", tu)
	}
	if why := w.setExcludes(app, pr, "carol"); why != "blocked: no gate line" {
		t.Errorf("set exclusion %q", why)
	}
	if warn := w.blockedWarning(pr); !strings.Contains(warn, "no gate line") || !strings.Contains(warn, "will refuse it") {
		t.Errorf("NOW warning %q", warn)
	}
	pr.Body = "Today's cut.\n\n**Release gate 2.1: pass** · all green\n"
	if k := w.kindChipText(pr); k == "blocked" || w.setExcludes(app, pr, "carol") != "" || w.blockedWarning(pr) != "" {
		t.Errorf("a gate line that passes reads blocked: %q", k)
	}
	w.cfg.RequiredLine = nil
	pr.Body = "Today's cut.\n"
	if w.kindChipText(pr) == "blocked" {
		t.Error("required_line unset, yet blocked")
	}
}

// TestAConflictingReleaseIsBlocked: a release GitHub reports as
// conflicting with its base reads blocked before NOW and is left out of
// the set; one still being computed is not.
func TestAConflictingReleaseIsBlocked(t *testing.T) {
	w, app := newWF(t, true)
	pr := approved(makeRelease(relOpts{}), "alice")
	pr.Mergeable = "CONFLICTING"
	if why := w.setExcludes(app, pr, "carol"); why != "blocked: conflicts with main" {
		t.Errorf("set exclusion %q", why)
	}
	if k := w.kindChipText(pr); k != "blocked" {
		t.Errorf("kind chip %q", k)
	}
	if tu := w.turn(app, pr); tu.What != "blocked: conflicts with main" || !strings.Contains(tu.Verb, "re-cut") {
		t.Errorf("turn %+v", tu)
	}
	if warn := w.blockedWarning(pr); !strings.Contains(warn, "conflicts with main") {
		t.Errorf("NOW warning %q", warn)
	}
	pr.Mergeable = "UNKNOWN"
	if w.setExcludes(app, pr, "carol") != "" || w.kindChipText(pr) == "blocked" {
		t.Error("UNKNOWN reads as a conflict")
	}
}
