package markdown

import (
	"strings"
	"testing"
)

// TestTableSeparatorOneHyphen: GFM takes one or more hyphens per
// delimiter cell, colons optional, so these tables lay out (no raw
// pipes) instead of falling back to the source text.
func TestTableSeparatorOneHyphen(t *testing.T) {
	for _, sep := range []string{"|--|--|", "|:-|-:|", "| - | :-: |", "|-|-|"} {
		texts, _ := rendered("| name | count |\n" + sep + "\n| alice | 3 |")
		joined := strings.Join(texts, "\n")
		if strings.Contains(joined, "|") || !strings.Contains(joined, Glyphs.VBar) {
			t.Errorf("%s: not laid out:\n%s", sep, joined)
		}
	}
	texts, _ := rendered("| n |\n|-|\n| 1 |")
	if strings.Contains(strings.Join(texts, "\n"), "|") {
		t.Errorf("a one-column table lays out: %q", texts)
	}
}

// TestTableDataRowIsNotASeparator: a second row that only starts like a
// delimiter row ("| -5 | x |") leaves the table raw.
func TestTableDataRowIsNotASeparator(t *testing.T) {
	texts, _ := rendered("| delta | note |\n| -5 | x |")
	if !strings.Contains(strings.Join(texts, "\n"), "| -5 | x |") {
		t.Errorf("no separator, raw rows: %q", texts)
	}
}
