package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestStatusNeverCutsAURL: a status line wider than the screen ends on
// an ellipsis, but never inside a URL: one cut mid-way reads as another
// address. The cut moves back to the space before it.
func TestStatusNeverCutsAURL(t *testing.T) {
	inUnicode(t)
	segs := []text.Seg{text.S(" opened https://github.com/acme/infra/actions/runs/7101 in the browser", "toast.ok")}
	for _, w := range []int{20, 40, 60} {
		got := text.SegsText(ellipStatus(segs, w))
		if strings.Contains(got, "https") && !strings.Contains(got, "runs/7101") {
			t.Errorf("width %d cuts the URL: %q", w, got)
		}
		if text.Width(got) > w || !strings.HasSuffix(got, "…") {
			t.Errorf("width %d: %q", w, got)
		}
	}
	if got := text.SegsText(ellipStatus(segs, 64)); !strings.Contains(got, "runs/7101 in the") || !strings.HasSuffix(got, "…") || text.Width(got) != 64 {
		t.Errorf("a cut after the URL stays where it falls: %q", got)
	}
}
