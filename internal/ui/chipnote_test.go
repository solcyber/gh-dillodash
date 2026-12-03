package ui

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// noteStub adds a second chip to #101.
type noteStub struct{ workflow.Base }

func (noteStub) Name() string { return "note_stub" }
func (noteStub) ChipNote(pr, _ *model.PR) (string, string) {
	if pr.Number == 101 {
		return "preflight running", "chip.state"
	}
	return "", ""
}

// TestAChipNoteIsAppended: a workflow's second chip shows beside the
// row's own chip, which stays, and the row still counts as on you.
func TestAChipNoteIsAppended(t *testing.T) {
	h := newHarness(t)
	set, err := workflow.NewSet(nil, noteStub{})
	if err != nil {
		t.Fatal(err)
	}
	h.m.wf = set
	h.load()
	var row string
	for _, l := range strings.Split(h.screen(), "\n") {
		if strings.Contains(l, "#101") && strings.Contains(l, "widen the deploy role") {
			row = l
		}
	}
	if !strings.Contains(row, "preflight running") || !strings.Contains(row, "awaiting review") {
		t.Errorf("row %q", row)
	}
	if !strings.Contains(h.screen(), "1 on you") {
		t.Errorf("no longer on you:\n%s", h.screen())
	}
}
