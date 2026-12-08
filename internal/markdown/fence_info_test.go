package markdown

import "testing"

// TestBacktickInfoStringIsNotAFence: GFM forbids a backtick in a
// backtick fence's info string, so a line of inline code that starts
// with three backticks is a paragraph and opens no fence.
func TestBacktickInfoStringIsNotAFence(t *testing.T) {
	texts, band := rendered("```npm ci``` fails on a clean checkout\n\nThe next paragraph.")
	for i, b := range band {
		if b {
			t.Fatalf("no code band: line %d %q of %q", i, texts[i], texts)
		}
	}
	if findLine(texts, "The next paragraph.") < 0 {
		t.Errorf("the next paragraph shows: %q", texts)
	}
}

// TestTildeFenceTakesBackticks: a tilde fence's info string may hold
// backticks; its first word is still the language.
func TestTildeFenceTakesBackticks(t *testing.T) {
	texts, band := rendered("~~~ sh `odd` info\necho hi\n~~~\nafter")
	if len(texts) == 0 || !band[0] || texts[0] != " sh" {
		t.Errorf("a tilde fence opens, labeled sh: %q", texts)
	}
	if i := findLine(texts, "echo hi"); i < 0 || !band[i] {
		t.Errorf("its body is code: %q", texts)
	}
	if i := findLine(texts, "after"); i < 0 || band[i] {
		t.Errorf("it closes: %q", texts)
	}
}

// TestFenceClosesOnItsOwnKind: a fence closes only on the same character,
// at least as many, with nothing after.
func TestFenceClosesOnItsOwnKind(t *testing.T) {
	texts, band := rendered("````\n~~~~\n```\n```` go\n````\nafter")
	for _, want := range []string{"~~~~", "```", "```` go"} {
		i := -1
		for k, s := range texts {
			if s == " "+want || s == want {
				i = k
			}
		}
		if i < 0 || !band[i] {
			t.Errorf("%q is content: %q", want, texts)
		}
	}
	if i := findLine(texts, "after"); i < 0 || band[i] {
		t.Errorf("the four-backtick line closes it: %q", texts)
	}
}
