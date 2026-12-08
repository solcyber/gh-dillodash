package canvas

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestConjunctIsOneCell: the canvas cuts text into the clusters
// text.Width measures, so an Indic conjunct (क्ष) is one cell, an emoji
// ZWJ sequence and a flag one two-cell glyph each, and nothing after
// them shifts.
func TestConjunctIsOneCell(t *testing.T) {
	for _, c := range []struct {
		s     string
		cells []string
	}{
		{"क्षa", []string{"क्ष", "a"}},
		{"👨\u200d👩\u200d👧b", []string{"👨\u200d👩\u200d👧", "b"}},
		{"🇺🇸c", []string{"🇺🇸", "c"}},
		{"éd", []string{"é", "d"}},
	} {
		cv := New(text.Width(c.s), 1)
		cv.PutStr(0, 0, c.s, "text")
		var got []string
		cv.Walk(func(_, _ int, ce CellInfo) { got = append(got, ce.Glyph) })
		if len(got) != len(c.cells) {
			t.Errorf("%q: cells %q, want %q", c.s, got, c.cells)
			continue
		}
		for i := range got {
			if got[i] != c.cells[i] {
				t.Errorf("%q: cells %q, want %q", c.s, got, c.cells)
				break
			}
		}
	}
	// drawn from left of the canvas, the conjunct is skipped whole
	cv := New(3, 1)
	cv.PutStr(0, -1, "क्षxy", "text")
	if got := cv.Text(0); got != "xy " {
		t.Errorf("skipped from the left: %q", got)
	}
}
