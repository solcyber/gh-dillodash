package widgets

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/canvas"
)

// TestPickWrapsALongEntry: an entry wider than the box wraps at its
// words onto a second line, under its description, instead of running
// off the box mid-word ("…it needs a fresh approve to"); the entries
// after it and the hint still show.
func TestPickWrapsALongEntry(t *testing.T) {
	long := "/window-cancel #64     takes it out of this window; it needs a fresh approve to queue again"
	p := NewPick("window 2031-04-16 22:00 UTC", []string{"/attend (not now)      you're already attending", long, "open manifest #20"}, "")
	c := canvas.New(60, 20)
	p.Draw(c, nil)
	screen := strings.Join(c.Lines(), "\n")
	var body []string
	for _, l := range c.Lines() {
		if i := strings.Index(l, "│"); i >= 0 {
			body = append(body, l)
		}
	}
	joined := strings.Join(body, " ")
	for _, word := range strings.Fields(long) {
		if !strings.Contains(joined, word) {
			t.Errorf("%q is missing or cut:\n%s", word, screen)
		}
	}
	if !strings.Contains(screen, "3 open manifest #20") || !strings.Contains(screen, "Esc cancels") {
		t.Errorf("the entries after the long one, or the hint, went missing:\n%s", screen)
	}
	// the continuation sits under the description, not under the number
	for i, l := range c.Lines() {
		if strings.Contains(l, "/window-cancel") {
			next := c.Lines()[i+1]
			if col, want := strings.Index(next, strings.TrimSpace(strings.Split(next, "│")[1])), strings.Index(l, "takes"); col != want {
				t.Errorf("the continuation starts at %d, the description at %d:\n%s", col, want, screen)
			}
		}
	}
}
