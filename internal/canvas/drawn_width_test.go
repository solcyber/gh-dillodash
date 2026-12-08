package canvas

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// TestEllipsizedRowFitsAsDrawn: a row cut to n cells with EllipSegs
// draws in n cells, a tab or an escape in its title included: the cut
// measures what the canvas draws.
func TestEllipsizedRowFitsAsDrawn(t *testing.T) {
	row := []text.Seg{text.S("#12 ", "num"), text.S("ci:\tfix \x1b[1mbold\x1b[0m", "title"), text.S("  @alice", "author")}
	for n := 1; n <= 40; n++ {
		c := New(60, 1)
		if x := c.Put(0, 0, text.EllipSegs(row, n)...); x > n {
			t.Errorf("cut to %d, drawn to column %d: %q", n, x, c.Text(0))
		}
	}
}
