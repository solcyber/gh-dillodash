package ui

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestPatchBuiltOncePerWidth: the diff is wrapped once for a file and a
// width; a second frame at the same width draws the lines it has, not
// a fresh wrap of the whole patch.
func TestPatchBuiltOncePerWidth(t *testing.T) {
	h := newHarness(t)
	h.load()
	h.m.files = []model.PRFile{{Filename: "main.tf", Status: "modified", Additions: 1, Deletions: 1, Patch: "@@ -1 +1 @@\n-a = 1\n+a = 2"}}
	h.m.fileSel = 0
	h.m.openPatch()
	h.screen()
	if len(h.m.patchLines) == 0 {
		t.Fatal("no patch lines after the first frame")
	}
	first := &h.m.patchLines[0]
	h.screen()
	if &h.m.patchLines[0] != first {
		t.Errorf("the second frame at the same width rebuilt the diff (stamp %+v, width %d)", h.m.patchStamp, h.m.w)
	}
}
