package text

import "testing"

// TestBidiOverridesAreDrawnAsControls: a right-to-left override in a
// title would reorder the rest of the row on the terminal; it is drawn
// as a control, measured as drawn, and the plain marks stay.
func TestBidiOverridesAreDrawnAsControls(t *testing.T) {
	for _, r := range []rune{0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069, 0x2028, 0x2029} {
		s := "fix " + string(r) + "txt.exe"
		got := Clean(s)
		if got != "fix ·txt.exe" {
			t.Errorf("U+%04X: Clean = %q", r, got)
		}
		if Width(s) != Width(got) {
			t.Errorf("U+%04X: Width %d, drawn %d", r, Width(s), Width(got))
		}
	}
	for _, r := range []rune{0x200e, 0x200f, 0x061c} {
		if s := "a" + string(r) + "b"; Clean(s) != s {
			t.Errorf("U+%04X: a plain mark was changed: %q", r, Clean(s))
		}
	}
}
