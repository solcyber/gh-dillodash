package config

import (
	"strings"
	"testing"
)

// TestBlockedLine: both keys compile per line; a bad expression is an
// error; unblocked_line alone warns.
func TestBlockedLine(t *testing.T) {
	cfg, err := Parse([]byte(minimal+"[workflows.release_pr]\nenabled = true\nblocked_line = '^\\*\\*Gate [0-9.]+: BLOCKED\\*\\*'\nunblocked_line = '^Waiver: '\n"), "ok", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if rp := cfg.ReleasePR; rp.BlockedLine == nil || !rp.BlockedLine.MatchString("intro\n**Gate 4: BLOCKED** · x") || !rp.UnblockedLine.MatchString("a\nWaiver: acme/x#1") {
		t.Errorf("not per line: %+v", rp)
	}
	if _, err := Parse([]byte(minimal+"[workflows.release_pr]\nenabled = true\nblocked_line = '('\n"), "bad", Overrides{}); err == nil || !strings.Contains(err.Error(), "blocked_line") {
		t.Errorf("bad expression: %v", err)
	}
	cfg, err = Parse([]byte(minimal+"[workflows.release_pr]\nenabled = true\nunblocked_line = '^Waiver: '\n"), "warn", Overrides{})
	if err != nil || !strings.Contains(strings.Join(cfg.Warnings, "\n"), "unblocked_line") {
		t.Errorf("warning: %v %v", err, cfg.Warnings)
	}
}
