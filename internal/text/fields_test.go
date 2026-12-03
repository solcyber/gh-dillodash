package text

import "testing"

// chip builds a chip as scenes.Chip does: its caps in "cap:<style>".
func chip(label, style string) []Seg {
	return []Seg{S("▐", "cap:"+style), S(label, style), S("▌", "cap:"+style)}
}

// TestEllipSegsKeepsChipsWhole: a cut that falls inside a chip drops
// the chip whole; it never shows a cut label or loses its closing cap
// and runs into what follows.
func TestEllipSegsKeepsChipsWhole(t *testing.T) {
	row := append([]Seg{S("#91  ", "num")}, chip("needs approval", "chip.await")...)
	row = append(row, S(" release/2026-10-28", "title"))
	for _, w := range []int{9, 18, 21} {
		if got := SegsText(EllipSegs(row, w)); got != "#91  …" {
			t.Errorf("width %d: %q", w, got)
		}
	}
	// a cut after the chip is a plain cut
	if got := SegsText(EllipSegs(row, 26)); got != "#91  ▐needs approval▌ rel…" {
		t.Errorf("cut after the chip: %q", got)
	}
}

// TestFitFieldsDropsWholeFields: a row too wide loses its last fields
// whole, never a field's letters; the first stays, ellipsized if alone
// too wide.
func TestFitFieldsDropsWholeFields(t *testing.T) {
	more := []Seg{S("  #20", "faint"), S("  attending: @alice", "info")}
	fields := append([][]Seg{{S("window 22:00 UTC, tonight", "sub")}}, Fields(more)...)
	if got := SegsText(FitFields(fields, 80)); got != "window 22:00 UTC, tonight  #20  attending: @alice" {
		t.Errorf("all fit: %q", got)
	}
	if got := SegsText(FitFields(fields, 40)); got != "window 22:00 UTC, tonight  #20" {
		t.Errorf("the attendance goes whole: %q", got)
	}
	if got := SegsText(FitFields(fields, 10)); got != "window 22…" {
		t.Errorf("the first alone: %q", got)
	}
	if n := len(Fields([]Seg{S("a", "x"), S(" b", "x"), S("  c", "x")})); n != 2 {
		t.Errorf("Fields split at a two-space lead only: %d fields", n)
	}
}

// TestColumnMarks: a mark rides on its segment and ColAt finds its
// column; the marks are not attributes anyone draws.
func TestColumnMarks(t *testing.T) {
	row := []Seg{S("#1 ", "num"), Mark(S("bob ", "author"), ColWho), Mark(S("title", "title"), ColTitle)}
	if x, i := ColAt(row, ColWho); x != 3 || i != 1 {
		t.Errorf("ColWho at %d (seg %d)", x, i)
	}
	if x, _ := ColAt(row, ColTitle); x != 7 {
		t.Errorf("ColTitle at %d", x)
	}
	if x, i := ColAt(row, ColChip); x != -1 || i != -1 {
		t.Errorf("no chip: %d %d", x, i)
	}
	if Cols&(Bold|Underline|Reverse) != 0 {
		t.Error("a column mark shares a bit with a drawn attribute")
	}
}
