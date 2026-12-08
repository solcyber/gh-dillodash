package text

import "testing"

// TestWidthIsDrawnWidth: Width measures text as the canvas draws it,
// after Clean: a tab runs to its tab stop and an escape or other control
// character is a one-cell dot, so a title holding one cannot push a
// row's later fields off the edge.
func TestWidthIsDrawnWidth(t *testing.T) {
	for _, c := range []struct {
		s string
		w int
	}{
		{"fix\tlint", 12},            // "fix" + 5 spaces + "lint"
		{"日本\tx", 9},                 // the tab stop counts the wide cells
		{"\x1b[31mred\x1b[0m", 12},   // every byte of the escape shows
		{"a\u0085b", 3},              // a C1 control is a dot too
		{"line one\r\nline two", 17}, // CRLF flattens to one space
		{"bad \xff byte", 10},        // invalid UTF-8 is U+FFFD
	} {
		if got := Width(c.s); got != c.w {
			t.Errorf("Width(%q) = %d, want %d", c.s, got, c.w)
		}
		if got, want := Width(c.s), Width(Clean(c.s)); got != want {
			t.Errorf("Width(%q) = %d, but it draws %d", c.s, got, want)
		}
	}
}

// TestClipFitsAsDrawn: Clip, Ellip, Pad, EllipSegs and FitFields keep to
// their width once the result is cleaned for drawing.
func TestClipFitsAsDrawn(t *testing.T) {
	title := "ci:\tfix \x1b[1mbold\x1b[0m title"
	for n := 0; n <= Width(title)+2; n++ {
		if w := Width(Clean(Clip(title, n))); w > n {
			t.Errorf("Clip(%d) draws %d", n, w)
		}
		if w := Width(Clean(Ellip(title, n))); w > n {
			t.Errorf("Ellip(%d) draws %d", n, w)
		}
		if w := Width(Clean(Pad(title, n))); w != n {
			t.Errorf("Pad(%d) draws %d", n, w)
		}
	}
	row := []Seg{S("#12 ", "num"), S(title, "title"), S("  @alice", "author")}
	for n := 1; n <= 40; n++ {
		drawn := 0
		for _, s := range EllipSegs(row, n) {
			drawn += Width(Clean(s.Text))
		}
		if drawn > n {
			t.Errorf("EllipSegs(%d) draws %d", n, drawn)
		}
	}
	fields := [][]Seg{{S(title, "title")}, {S("  #20", "faint")}}
	if got := SegsText(FitFields(fields, Width(Clean(title))+4)); got != title {
		t.Errorf("the second field no longer fits beside the tab-widened title: %q", got)
	}
}
