package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestAMarkRefusalSaysWhatEachSideShows: m on a row whose list copy and
// opened detail differ says which shows what, whichever is newer.
func TestAMarkRefusalSaysWhatEachSideShows(t *testing.T) {
	h := setWorld(t)
	h.selectPR(101)
	h.named("enter")
	h.key('q')
	h.setOn101(func(p *model.PR) { p.HeadRefOid = strings.Repeat("e", 40) })
	h.refreshNow()
	h.selectPR(101)
	h.key('m')
	if !strings.Contains(h.m.status, "the list shows it at eeeeeee, you opened aaaaaaa") {
		t.Errorf("a moved head: %q", h.m.status)
	}
	h.mark(101)
	h.mark(101) // unmark: the next refusal is m's, not an unmark's
	h.setOn101(func(p *model.PR) { p.BaseRefName, p.UpdatedAt = "release/2026-12", t0.Add(time.Minute) })
	h.refreshNow()
	h.selectPR(101)
	h.key('m')
	if !strings.Contains(h.m.status, "the list shows it against release/2026-12, you opened it against main") {
		t.Errorf("a retarget: %q", h.m.status)
	}
}
