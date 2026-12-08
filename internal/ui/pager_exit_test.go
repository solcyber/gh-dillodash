package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// exitedWith stands in for a pager that ran and exited non-zero.
type exitedWith int

func (e exitedWith) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exitedWith) ExitCode() int { return int(e) }

// TestPagerNonZeroExitIsNotAFailedStart: a pager that ran and exited
// non-zero says so; "couldn't start the pager" is for one that never ran.
func TestPagerNonZeroExitIsNotAFailedStart(t *testing.T) {
	h := newHarness(t)
	h.load()
	h.gh.Diffs = map[model.Ident]string{{Repo: infra, Number: 101}: "diff --git a/main.tf b/main.tf\n"}
	h.named("enter")
	h.m.tp.RunExternal = func([]string) error { return exitedWith(2) }
	h.key('v')
	if got := h.m.errText; strings.Contains(got, "couldn't start") || !strings.Contains(got, "exited with status 2") {
		t.Errorf("a pager that exited 2: %q", got)
	}
}
