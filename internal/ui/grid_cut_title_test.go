package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestAlignGridTakesACutTitleOnTheGrid: a row whose title its own
// layout already cut moves onto the grid with the rest, its title cut
// a little more; a row with a whole title, or a chip after its title,
// still keeps its own layout rather than lose any of it.
func TestAlignGridTakesACutTitleOnTheGrid(t *testing.T) {
	inUnicode(t)
	title := func(s string) text.Seg { return text.Mark(text.S(s, "title"), text.ColTitle) }
	cutTitle := func(s string) text.Seg { return text.Mark(title(s), text.ColCut) }
	who := func(s string) text.Seg { return text.Mark(text.S(s, "author"), text.ColWho) }
	rows := [][]text.Seg{
		{text.S("infra run 412   ", "num"), who("bob   "), title("deploy tier=prod")},
		{text.S("infra#41 ", "num"), who("bob   "), cutTitle("widen the deploy role to the ware…")},
		{text.S("infra#42 ", "num"), who("bob   "), title("rotate the mail signing keys"), text.S(" auto-merge armed", "chip")},
	}
	limits := []int{50, text.SegsWidth(rows[1]), text.SegsWidth(rows[2])}
	alignGrid(rows, limits)
	x0, _ := text.ColAt(rows[0], text.ColWho)
	x1, _ := text.ColAt(rows[1], text.ColWho)
	if x0 != x1 {
		t.Errorf("the cut title's row is off the grid: author at %d, the others at %d", x1, x0)
	}
	if w := text.SegsWidth(rows[1]); w > limits[1] {
		t.Errorf("the row grew past its room: %d > %d", w, limits[1])
	}
	if got := text.SegsText(rows[1]); !strings.HasSuffix(got, "…") || !strings.Contains(got, "widen the deploy") {
		t.Errorf("the title is cut again, on an ellipsis: %q", got)
	}
	// a cut title that fits whole once its ellipsis is gone still ends on one
	cut := [][]text.Seg{
		{text.S("infra run 412   ", "num"), title("deploy tier=prod · v2026.10.28")},
		{text.S("infra run 4 ", "num"), cutTitle("deploy tier=prod · v2026.…")},
	}
	climits := []int{50, text.SegsWidth(cut[1]) + 3}
	alignGrid(cut, climits)
	if got := text.SegsText(cut[1]); !strings.HasSuffix(got, "…") || text.SegsWidth(cut[1]) > climits[1] {
		t.Errorf("a recut title must end on its ellipsis within its room: %q (%d > %d?)", got, text.SegsWidth(cut[1]), climits[1])
	}
	// a whole title that happens to end on an ellipsis is not a cut one
	whole := [][]text.Seg{
		{text.S("infra run 412   ", "num"), who("bob   "), title("x")},
		{text.S("infra#41 ", "num"), who("bob   "), title("Investigate the flaky deploy tests...")},
	}
	wlimits := []int{80, text.SegsWidth(whole[1])}
	alignGrid(whole, wlimits)
	if got := text.SegsText(whole[1]); !strings.HasSuffix(got, "tests...") {
		t.Errorf("a whole title was cut for the grid: %q", got)
	}
	if x2, _ := text.ColAt(rows[2], text.ColWho); x2 != 9 {
		t.Errorf("a row with a chip after its title moved and would lose it: author at %d", x2)
	}
}
