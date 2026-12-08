package markdown

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestLinkURLWithParens: a link's URL may hold balanced parentheses.
func TestLinkURLWithParens(t *testing.T) {
	for _, c := range []struct{ src, url, tail string }{
		{"[Go](https://en.wikipedia.org/wiki/Go_(programming_language)) rocks",
			"https://en.wikipedia.org/wiki/Go_(programming_language)", " rocks"},
		{"[f](https://example.com/a_(b_(c))) x", "https://example.com/a_(b_(c))", " x"},
		{"[plain](https://example.com/x) (aside)", "https://example.com/x", " (aside)"},
	} {
		segs := Inline(c.src, "text", nil)
		if len(segs) != 3 || segs[0].Style != "md.link" || segs[1] != text.S(" <"+c.url+">", "md.url") ||
			segs[2] != text.S(c.tail, "text") {
			t.Errorf("%q: %+v", c.src, segs)
		}
	}
}
