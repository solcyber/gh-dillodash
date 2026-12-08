package workflow

import (
	"reflect"
	"testing"
)

func TestTitleRoom(t *testing.T) {
	// 80 - (4 + 4+1) - (10+1) - (3+1) = 56; a "num" entry counts once
	if got := TitleRoom(Layout{"chip": 10, "age": 3}, 80, 4); got != 56 {
		t.Errorf("TitleRoom = %d", got)
	}
	if got := TitleRoom(Layout{"chip": 10, "age": 3, "num": 4}, 80, 4); got != 56 {
		t.Errorf("with num = %d", got)
	}
}

// FitColumns sheds columns in order only until the title has its room,
// and always sets the number column.
func TestFitColumns(t *testing.T) {
	cols := func() Layout { return Layout{"chip": 10, "author": 14, "age": 3, "repo": 12} }
	// the columns and their gaps take 43 cells, the gutter, icon and
	// number 9: at 80 the title has 28
	for _, c := range []struct {
		w, room int
		want    Layout
	}{
		{80, MinTitle, Layout{"chip": 10, "author": 14, "age": 3, "repo": 12, "num": 4}},
		{75, MinTitle, Layout{"chip": 10, "author": 14, "repo": 12, "num": 4}}, // 23, then 27 without age
		{60, MinTitle, Layout{"chip": 10, "repo": 12, "num": 4}},               // age, then author
		{40, MinTitle, Layout{"chip": 10, "num": 4}},                           // the order runs out
		{60, 12, Layout{"chip": 10, "author": 14, "repo": 12, "num": 4}},       // a smaller room keeps more
	} {
		got := FitColumns(cols(), c.w, 4, c.room, "age", "author", "repo")
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("w %d room %d: %v, want %v", c.w, c.room, got, c.want)
		}
	}
	// fitting twice (a layout that sets num, then narrows more) counts
	// the number column once
	once := FitColumns(cols(), 75, 4, MinTitle, "age")
	if again := FitColumns(once, 75, 4, MinTitle, "author"); again["author"] != 14 {
		t.Errorf("a second fit at the same width dropped more: %v", again)
	}
}

func TestMatchesTerms(t *testing.T) {
	parts := []string{"failed", "run", "acme/infra", "CI", "Fix the Deploy Role", "alice"}
	for _, c := range []struct {
		terms []string
		want  bool
	}{
		{nil, true},
		{[]string{"deploy"}, true},         // the parts are lower-cased
		{[]string{"infra", "alice"}, true}, // every term
		{[]string{"infra", "bob"}, false},
		{[]string{"run acme"}, true}, // the parts are joined with spaces
		{[]string{"Deploy"}, false},  // the terms are lower case already
	} {
		if got := MatchesTerms(parts, c.terms); got != c.want {
			t.Errorf("%q: %v", c.terms, got)
		}
	}
}

func TestSection(t *testing.T) {
	type item struct{ name string }
	items := []*item{{"acme/infra deploy"}, {"acme/web-portal build"}, {"acme/infra lint"}}
	parts := func(it *item) []string { return []string{it.name} }
	rows := Section("failed runs", "fail", "failed_run", items, parts, []string{"infra"})
	if len(rows) != 3 || rows[0].Kind != "header" || rows[0].Item != "failed runs (2)" || rows[0].Meta["icon"] != "fail" {
		t.Fatalf("rows %+v", rows)
	}
	if rows[1].Kind != "failed_run" || rows[1].Item != items[0] || rows[2].Item != items[2] {
		t.Errorf("the matching items, in order: %+v", rows[1:])
	}
	if got := Section("failed runs", "fail", "failed_run", items, parts, []string{"nothing"}); got != nil {
		t.Errorf("no match is no section: %+v", got)
	}
	if got := Section("failed runs", "fail", "failed_run", []*item(nil), parts, nil); got != nil {
		t.Errorf("no items: %+v", got)
	}
}
