package releasepr

import (
	"regexp"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

const gateBody = "Today's cut.\n\n**Gate 4: BLOCKED** · coverage has new misses (\"ratchet 14 new\")\n\nUnits: #880 #881\n"

// TestABodyThatSaysBlockedIsFlagged: blocked_line marks the release on
// its row, its turn says why and what clears it, and the set leaves it
// out; an unblocked_line clears it.
func TestABodyThatSaysBlockedIsFlagged(t *testing.T) {
	w, app := newWF(t, true)
	w.cfg.BlockedLine = regexp.MustCompile(`(?m)^\*\*Gate [0-9.]+: BLOCKED\*\*`)
	w.cfg.UnblockedLine = regexp.MustCompile(`(?m)^Waiver: `)
	pr := approved(makeRelease(relOpts{}), "alice")
	pr.Body = gateBody
	line := w.blockedLine(pr)
	if line != `Gate 4: BLOCKED · coverage has new misses ("ratchet 14 new")` {
		t.Fatalf("blocked line %q", line)
	}
	if k := w.kindChipText(pr); k != "blocked" || w.kindChipStyle(pr, k) != "chip.fail" {
		t.Errorf("kind chip %q", k)
	}
	tu := w.turn(app, pr)
	if tu.Kind != workflow.TurnFailed || !strings.Contains(tu.What, "Gate 4: BLOCKED") || tu.Verb == "" {
		t.Errorf("turn %+v", tu)
	}
	if next := text.SegsText(w.nextSegs(app, pr)); strings.Contains(next, "re-runs") || !strings.Contains(next, "unblocking line") {
		t.Errorf("next line %q offers runs", next)
	}
	if why := w.setExcludes(app, pr, "carol"); !strings.HasPrefix(why, "blocked: Gate 4") {
		t.Errorf("set exclusion %q", why)
	}
	if !strings.Contains(w.blockedWarning(pr), "will refuse it") {
		t.Errorf("NOW warning %q", w.blockedWarning(pr))
	}
	pr.Body += "\nWaiver: acme/web-portal#30\n"
	if w.blockedLine(pr) != "" || w.kindChipText(pr) == "blocked" || w.blockedWarning(pr) != "" {
		t.Error("the waiver line does not clear it")
	}
	w.cfg.BlockedLine = nil
	pr.Body = gateBody
	if w.blockedLine(pr) != "" {
		t.Error("blocked_line unset, yet blocked")
	}
}

// TestARefusalSaysWhyAndWhatNext: a refused release's turn carries the
// refusal's reason, and its hint says to fix it and A again, not x/X.
func TestARefusalSaysWhyAndWhatNext(t *testing.T) {
	w, app := newWF(t, true)
	pr := approved(makeRelease(relOpts{}), "alice")
	w.mu.Lock()
	w.progress[pr.Ident()] = &track{repo: pr.Repo, number: pr.Number, cur: Progress{Phase: PhaseRefused, Terminal: true,
		Detail: "acme/web-portal release is BLOCKED by gate 4 (new coverage misses). Fix it on stage and re-cut, or add a waiver line."}}
	w.mu.Unlock()
	tu := w.turn(app, pr)
	if tu.Kind != workflow.TurnFailed || tu.What != "release refused: acme/web-portal release is BLOCKED by gate 4 (new coverage misses)" {
		t.Errorf("turn what %q", tu.What)
	}
	next := text.SegsText(w.nextSegs(app, pr))
	if !strings.Contains(next, "fix what it names, then A posts the command again") || strings.Contains(next, "re-runs") {
		t.Errorf("next line %q", next)
	}
}
