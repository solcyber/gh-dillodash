package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/glyphs"
	"github.com/solcyber/gh-dillodash/internal/text"
)

// inUnicode draws a test in the Unicode set (… and ·), whatever set the
// test before it left.
func inUnicode(t *testing.T) {
	was := glyphs.Active()
	glyphs.Use(glyphs.Unicode)
	t.Cleanup(func() { glyphs.Use(was) })
}

// TestAlignGridLeavesATitleItsRoom: a row moves onto its section's grid
// only while its title keeps minAlignedTitle cells, and a row with no
// title (a night's timeline) only when nothing of it is cut.
func TestAlignGridLeavesATitleItsRoom(t *testing.T) {
	row := func(lead string, title string) []text.Seg {
		return []text.Seg{text.S(lead, "num"), text.Mark(text.S(title, "title"), text.ColTitle)}
	}
	rows := [][]text.Seg{row("#1 repo chip ", "a title"), row("#2 ", "another title"), row("#3 ", "x")}
	alignGrid(rows, []int{60, 60, 14})
	x0, _ := text.ColAt(rows[0], text.ColTitle)
	x1, _ := text.ColAt(rows[1], text.ColTitle)
	x2, _ := text.ColAt(rows[2], text.ColTitle)
	if x0 != 13 || x1 != 13 {
		t.Errorf("titles at %d and %d, want 13", x0, x1)
	}
	if x2 != 3 {
		t.Errorf("a row whose title would keep too little moved: %d", x2)
	}
	timeline := [][]text.Seg{
		{text.S("#20 ", "num"), text.MarkFirst([]text.Seg{text.S("▐", "cap:c"), text.S("x", "c"), text.S("▌", "cap:c")}, text.ColChip)[0], text.S("x", "c"), text.S("▌", "cap:c"), text.S(" 22:00 ───── 23:00", "faint")},
		{text.S("#64 db-migrations ", "num"), text.Mark(text.S("▐", "cap:c"), text.ColChip), text.S("y▌", "c")},
	}
	alignGrid(timeline, []int{text.SegsWidth(timeline[0]), 60})
	if x, _ := text.ColAt(timeline[0], text.ColChip); x != 4 {
		t.Errorf("a full row with no title moved and lost its end: chip at %d", x)
	}
}

// TestPackFieldsKeepsFieldsWhole: a row of fields wraps between them,
// never inside one, and a new line drops the separator that led it.
func TestPackFieldsKeepsFieldsWhole(t *testing.T) {
	inUnicode(t)
	sep := text.S("  ·  ", "rule")
	meta := []text.Seg{text.S("@ bob", "author"), sep, text.S("» warehouse-role → main", "md.inline"), sep,
		text.S("+84 −12", "add"), text.S(" in 2 files", "faint"), sep, text.S("CI √√√", "faint")}
	var got []string
	for _, l := range packFields(meta, 40, nil, nil) {
		got = append(got, text.SegsText(l))
	}
	want := []string{"@ bob  ·  » warehouse-role → main", "+84 −12 in 2 files  ·  CI √√√"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("packed %q, want %q", got, want)
	}
}
