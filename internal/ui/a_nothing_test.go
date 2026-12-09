package ui

import (
	"strings"
	"testing"
)

// TestAInTheListWithNothingToDoSaysWhere: A on a plain PR row, nothing
// marked and no workflow taking A there, says where A works instead of
// doing nothing in silence.
func TestAInTheListWithNothingToDoSaysWhere(t *testing.T) {
	h := setWorld(t)
	h.selectPR(103)
	h.key('A')
	if !strings.Contains(h.m.status, "approves in a PR's detail") {
		t.Errorf("A said nothing: %q", h.m.status)
	}
}

// TestTheHelpLegendShowsTheReviewChips: the help's legend has the
// no-review chips and the marked glyph.
func TestTheHelpLegendShowsTheReviewChips(t *testing.T) {
	inUnicode(t)
	h := newHarness(t)
	h.load()
	h.key('?')
	s := h.screen()
	for i := 0; i < 40; i++ { // the legend is below the keys
		h.key('j')
		s += h.screen()
	}
	for _, want := range []string{"no review needed", "auto-merge armed", "auto-merge NOT armed", "marked (m)"} {
		if !strings.Contains(s, want) {
			t.Errorf("the help lacks %q:\n%s", want, s)
		}
	}
}
