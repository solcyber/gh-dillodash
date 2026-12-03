package config

import (
	"strings"
	"testing"
)

// TestRequiredLine: required_line compiles per line like blocked_line,
// is off by default, and a bad expression is an error.
func TestRequiredLine(t *testing.T) {
	cfg, err := Parse([]byte(minimal+"[workflows.release_pr]\nenabled = true\n"), "default", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ReleasePR.RequiredLine != nil {
		t.Error("required_line on by default")
	}
	cfg, err = Parse([]byte(minimal+"[workflows.release_pr]\nenabled = true\nrequired_line = '^\\*\\*Gate [0-9.]+: '\n"), "ok", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if re := cfg.ReleasePR.RequiredLine; re == nil || !re.MatchString("intro\n**Gate 4: pass** · x") || re.MatchString("intro **Gate 4: pass**") || len(cfg.Warnings) != 0 {
		t.Errorf("not per line: %v %v", re, cfg.Warnings)
	}
	if _, err := Parse([]byte(minimal+"[workflows.release_pr]\nenabled = true\nrequired_line = '('\n"), "bad", Overrides{}); err == nil || !strings.Contains(err.Error(), "required_line") {
		t.Errorf("bad expression: %v", err)
	}
}
