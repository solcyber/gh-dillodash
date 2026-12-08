package ui

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/text"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// TestPinNumCapKeepsAShortRepoWhole: on the narrowest your-turn table a
// run in a short-named repo shows whole ("infra run 412"), never clipped
// by one cell to "inf… run 412"; a long name still clips in its repo.
func TestPinNumCapKeepsAShortRepoWhole(t *testing.T) {
	n := pinNumCap(30)
	if got := text.EllipRef(workflow.Fold("infra", workflow.RunNum(412)), n); got != "infra run 412" {
		t.Errorf("narrow: %q in %d cells", got, n)
	}
	if got := text.EllipRef(workflow.Fold("web-portal", "release"), n); text.Width(got) > n {
		t.Errorf("a long ref fits its cap: %q", got)
	}
}
