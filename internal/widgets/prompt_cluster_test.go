package widgets

import "testing"

// TestPromptEditsClusters: the cursor moves, and Backspace and Delete
// remove, whole grapheme clusters: an e with a combining accent, a
// thumbs-up with its skin tone, a flag, an Indic conjunct.
func TestPromptEditsClusters(t *testing.T) {
	frozen(t)
	type step struct {
		key  Key
		text string
		pos  int
	}
	for _, c := range []struct {
		name, initial string
		steps         []step
	}{
		{"combining accent", "café", []step{
			{K("left"), "café", 3}, {K("right"), "café", 5},
			{K("backspace"), "caf", 3},
		}},
		{"typed accent joins its letter", "", []step{
			{R('e'), "e", 1}, {R('́'), "é", 2}, {K("left"), "é", 0},
			{K("delete"), "", 0},
		}},
		{"skin tone", "x👍🏽y", []step{
			{K("left"), "x👍🏽y", 3}, {K("left"), "x👍🏽y", 1}, {K("delete"), "xy", 1},
		}},
		{"flag", "🇺🇸🇩🇪", []step{
			{K("backspace"), "🇺🇸", 2}, {K("left"), "🇺🇸", 0}, {K("right"), "🇺🇸", 2},
		}},
		{"conjunct", "क्षa", []step{
			{K("left"), "क्षa", 3}, {K("backspace"), "a", 0},
		}},
		{"a regional indicator typed into a pair goes past the new flag", "🇺🇸🇩🇪", []step{
			{K("left"), "🇺🇸🇩🇪", 2}, {R('🇫'), "🇺🇸🇫🇩🇪", 4},
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := NewPrompt("> ", c.initial)
			for i, s := range c.steps {
				p.Handle(s.key)
				if p.Text() != s.text || p.Pos() != s.pos {
					t.Fatalf("step %d (%+v): text %q pos %d, want %q %d", i, s.key, p.Text(), p.Pos(), s.text, s.pos)
				}
			}
		})
	}
}
