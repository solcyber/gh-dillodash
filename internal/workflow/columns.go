package workflow

import (
	"fmt"
	"strings"
)

// MinTitle is the room FitColumns keeps for a row's title unless a
// layout says otherwise.
const MinTitle = 24

// TitleRoom is what cols leave a row's title in w cells: w less the
// gutter and the icon (4), the number column and its gap (numW+1), and
// every other column and its gap.
func TitleRoom(cols Layout, w, numW int) int {
	n := 4 + numW + 1
	for name, v := range cols {
		if name != "num" {
			n += v + 1
		}
	}
	return w - n
}

// FitColumns drops cols' columns in dropOrder until the title keeps room
// cells (TitleRoom), or the order runs out, then sets the number column
// cols["num"] to numW. It changes cols and returns it. Every row kind
// narrows this way, so a narrow terminal sheds the same columns first
// wherever they appear.
func FitColumns(cols Layout, w, numW, room int, dropOrder ...string) Layout {
	for _, name := range dropOrder {
		if TitleRoom(cols, w, numW) >= room {
			break
		}
		delete(cols, name)
	}
	cols["num"] = numW
	return cols
}

// MatchesTerms reports whether every filter term appears in parts,
// joined with spaces and lower-cased. The terms are the filter's words,
// lower case already; no terms match everything.
func MatchesTerms(parts, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	hay := strings.ToLower(strings.Join(parts, " "))
	for _, t := range terms {
		if !strings.Contains(hay, t) {
			return false
		}
	}
	return true
}

// Section is a workflow's list section: a header "title (N)" with icon,
// then a row of kind for each item whose search parts match terms, in
// the items' order. Nil when nothing matches: an empty section is not
// drawn.
func Section[T any](title, icon, kind string, items []T, parts func(T) []string, terms []string) []Row {
	var rows []Row
	for _, it := range items {
		if MatchesTerms(parts(it), terms) {
			rows = append(rows, Row{Kind: kind, Item: it})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	head := Row{Kind: "header", Item: fmt.Sprintf("%s (%d)", title, len(rows)), Meta: map[string]any{"icon": icon}}
	return append([]Row{head}, rows...)
}
