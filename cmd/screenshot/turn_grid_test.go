package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
)

// turnRows is the "your turn" section's rows: the lines after its header,
// up to the next section's.
func turnRows(lines []string) []string {
	i, _ := find(lines, "your turn")
	if i < 0 {
		return nil
	}
	var out []string
	for _, l := range lines[i+1:] {
		if strings.Contains(l, "────") || strings.TrimSpace(l) == "" {
			break
		}
		out = append(out, l)
	}
	return out
}

// TestTurnChipsShareAColumn: "your turn" mixes kinds, and each kind kept
// its own columns, so a release's "needs approval" sat after a repo
// column while a review's "re-review" sat right after its number: the
// chips zig-zagged down the section. The section is one table now; every
// row names its repo in its number and every chip starts in one cell.
func TestTurnChipsShareAColumn(t *testing.T) {
	for _, tc := range []struct {
		s    shot
		w, h int
	}{
		{day, 200, 50}, {day, 160, 40}, {day, 120, 40}, {day, 100, 30}, {day, 80, 24}, {day, 60, 20},
		{agent, 200, 40}, {agent, 100, 30},
	} {
		lines := screen(t, tc.s, tc.w, tc.h)
		rows := turnRows(lines)
		if len(rows) == 0 {
			t.Fatalf("%dx%d: no your-turn rows%s", tc.w, tc.h, dump(lines))
		}
		at := map[int]bool{}
		for _, r := range rows {
			i := strings.Index(r, "▐")
			if i < 0 {
				t.Errorf("%dx%d: a row with no chip: %q%s", tc.w, tc.h, r, dump(lines))
				continue
			}
			at[text.Width(r[:i])] = true
		}
		if len(at) != 1 {
			t.Errorf("%dx%d: chips start in %d columns%s", tc.w, tc.h, len(at), dump(lines))
		}
	}
}

// TestTurnRowsNameTheirRepo: in a view of several repos a your-turn
// release, deploy or run row kept its repo in a column of its own, and
// at 80 columns, with that column dropped, showed a bare "#412". Every
// row names its repo in its number now ("infra#412").
func TestTurnRowsNameTheirRepo(t *testing.T) {
	bare := regexp.MustCompile(`^.{4}#\d`)
	for _, w := range []int{200, 120, 80} {
		lines := screen(t, day, w, 30)
		for _, r := range turnRows(lines) {
			if bare.MatchString(r) {
				t.Errorf("%d columns: a bare number: %q%s", w, r, dump(lines))
			}
		}
	}
}
