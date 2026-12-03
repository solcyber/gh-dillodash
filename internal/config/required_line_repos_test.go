package config

import (
	"strings"
	"testing"
)

// TestRequiredLineRepos: required_line_repos parses as owner/name, empty
// by default; a bad entry is an error; set without required_line it
// warns.
func TestRequiredLineRepos(t *testing.T) {
	cfg, err := Parse([]byte(minimal+"[workflows.release_pr]\nenabled = true\nrequired_line = '^Gate '\nrequired_line_repos = [\"acme/web\", \"acme/api\"]\n"), "ok", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if r := cfg.ReleasePR.RequiredLineRepos; len(r) != 2 || r[0].String() != "acme/web" || len(cfg.Warnings) != 0 {
		t.Errorf("repos %v %v", r, cfg.Warnings)
	}
	if _, err := Parse([]byte(minimal+"[workflows.release_pr]\nenabled = true\nrequired_line_repos = [\"web\"]\n"), "bad", Overrides{}); err == nil || !strings.Contains(err.Error(), "required_line_repos") {
		t.Errorf("bad entry: %v", err)
	}
	cfg, err = Parse([]byte(minimal+"[workflows.release_pr]\nenabled = true\nrequired_line_repos = [\"acme/web\"]\n"), "warn", Overrides{})
	if err != nil || !strings.Contains(strings.Join(cfg.Warnings, "\n"), "required_line_repos") {
		t.Errorf("warning: %v %v", err, cfg.Warnings)
	}
}
