package ui

import (
	"strings"
	"testing"
)

// TestASetOfOneNamesThePR: one marked PR is asked about by name, not as
// "these 1".
func TestASetOfOneNamesThePR(t *testing.T) {
	h := setWorld(t)
	h.mark(104)
	var asked []string
	h.m.tp.Confirm = func(q string) bool { asked = append(asked, q); return false }
	h.key('A')
	if len(asked) != 1 || !strings.HasPrefix(asked[0], "approve #104 as alice?") || strings.Contains(asked[0], "these 1") {
		t.Fatalf("a set of one names its PR: %q", asked)
	}
}
