package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestTheMarksLeftOutAreNamed: a mark left out and kept is named in the
// status, so one off the list can be found again.
func TestTheMarksLeftOutAreNamed(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	changePR(h, 103, true, func(*model.PR) {})
	h.refreshNow()
	h.m.tp.Confirm = func(string) bool { return true }
	h.key('A')
	if !strings.Contains(h.m.status, "still marked: #103 (not in the list)") {
		t.Errorf("the status names #103 and why: %q", h.m.status)
	}
}
