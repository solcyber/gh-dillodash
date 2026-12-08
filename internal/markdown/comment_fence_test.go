package markdown

import (
	"strings"
	"testing"
)

// rendered is each line's text, and whether it sits on the code band.
func rendered(src string) (texts []string, band []bool) {
	for _, l := range Render(src, 100, false, nil) {
		texts = append(texts, l.Text())
		band = append(band, l.Band)
	}
	return texts, band
}

func findLine(texts []string, want string) int {
	for i, s := range texts {
		if strings.Contains(s, want) {
			return i
		}
	}
	return -1
}

// TestCommentInFenceIsCode: an unclosed "<!--" inside a code fence is
// code. It must not run on to a later comment's "-->" and swallow the
// closing fence and the paragraphs in between.
func TestCommentInFenceIsCode(t *testing.T) {
	src := "```html\n<!-- an opener with no close\n```\n\nA paragraph that must survive.\n\n" +
		"<!-- window-queue {\"plan_id\": \"0123456789abcdef\", \"night\": \"2027-01-05\"} -->\n"
	texts, band := rendered(src)
	if i := findLine(texts, "<!-- an opener with no close"); i < 0 || !band[i] {
		t.Errorf("the comment in the fence is code: %q", texts)
	}
	if i := findLine(texts, "A paragraph that must survive."); i < 0 || band[i] {
		t.Errorf("the paragraph after the fence survives, off the band: %q", texts)
	}
	if i := findLine(texts, "<!-- window-queue "+Glyphs.More+" -->"); i < 0 {
		t.Errorf("the long comment outside the fence still collapses: %q", texts)
	}
}

// TestCommentRunsToItsClose: a comment opened in the text runs to its
// "-->", fence lines and all (CommonMark's HTML block): it collapses
// whole, and what follows its close is read as usual.
func TestCommentRunsToItsClose(t *testing.T) {
	src := "<!-- opened before the fence, and long enough to collapse\n```\ncode -->\nmore text\n```\nafter"
	texts, band := rendered(src)
	if findLine(texts, "code -->") >= 0 {
		t.Errorf("the comment's own lines are drawn: %q", texts)
	}
	if i := findLine(texts, "more text"); i < 0 || band[i] {
		t.Errorf("the text after the comment is text: %q", texts)
	}
	if i := findLine(texts, "after"); i < 0 || !band[i] {
		t.Errorf("the fence after it is a fence: %q", texts)
	}
}
