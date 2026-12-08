package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestOneLineListShowsTheSelectedRow: with room for one row (a short
// terminal, or a tall confirm), the cursor's row is the row shown, not
// the section header above it.
func TestOneLineListShowsTheSelectedRow(t *testing.T) {
	h := newHarness(t)
	h.load()
	sel := -1
	for i := 1; i < len(h.m.rows); i++ {
		if h.m.rows[i-1].Kind == "header" && h.m.rows[i].Kind != "header" {
			sel = i
		}
	}
	if sel < 0 {
		t.Fatal("no row right under a header")
	}
	h.m.Update(tea.WindowSizeMsg{Width: 120, Height: 5})
	h.m.selected, h.m.listTop = sel, sel
	h.screen()
	if h.m.listVisible != 1 {
		t.Fatalf("visible = %d, want 1", h.m.listVisible)
	}
	if h.m.listTop != sel {
		t.Errorf("listTop = %d (a %s row); the selected row %d is not drawn", h.m.listTop, h.m.rows[h.m.listTop].Kind, sel)
	}
}
