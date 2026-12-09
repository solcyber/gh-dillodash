package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestAStopNamesTheMarksLeftOut: a set that stops still names the marks
// it left out and kept, as a set that finishes does.
func TestAStopNamesTheMarksLeftOut(t *testing.T) {
	h := setWorld(t)
	h.mark(101, 103)
	changePR(h, 103, true, func(*model.PR) {})
	h.refreshNow()
	h.gh.Fail["approve"] = &ghapi.Error{Status: 422, Message: "Unprocessable"}
	h.m.tp.Confirm = func(string) bool { return true }
	h.key('A')
	if e := h.m.errText; !strings.Contains(e, "review approval of #101 failed") || !strings.Contains(e, "still marked: #103 (not in the list)") {
		t.Errorf("the stop names #103: %q", e)
	}
}
