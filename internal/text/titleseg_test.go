package text

import "testing"

// TestTitleSegMarksOnlyACut: a title cut to its room is marked ColCut,
// a whole one (whatever it ends with) is not.
func TestTitleSegMarksOnlyACut(t *testing.T) {
	if s := TitleSeg("a long title that will not fit", 10, "title"); s.Extra&ColCut == 0 || s.Extra&ColTitle == 0 {
		t.Errorf("a cut title: %+v", s)
	}
	if s := TitleSeg("ends in dots...", 40, "title"); s.Extra&ColCut != 0 {
		t.Errorf("a whole title marked cut: %+v", s)
	}
}
