package config

import (
	"strings"
	"testing"
)

// TestNoRunnerAfterSecs: 600 by default, 0 turns it off, and a value
// below the floor is raised to it with a warning.
func TestNoRunnerAfterSecs(t *testing.T) {
	base := minimal + "[workflows.maintenance_window]\nenabled = true\n[workflows.release_pr]\nenabled = true\n"
	for _, c := range []struct {
		extra string
		want  int
		warn  string
	}{
		{"", 600, ""},
		{"no_runner_after_secs = 0\n", 0, ""},
		{"no_runner_after_secs = 1800\n", 1800, ""},
		{"no_runner_after_secs = 5\n", MinNoRunnerAfterSecs, "[workflows.release_pr] no_runner_after_secs: 5 is below the floor of 60, using 60"},
	} {
		cfg, err := parse(t, base+c.extra)
		if err != nil {
			t.Fatalf("%q: %v", c.extra, err)
		}
		if got := cfg.ReleasePR.NoRunnerAfterSecs; got != c.want {
			t.Errorf("%q: no_runner_after_secs = %d, want %d", c.extra, got, c.want)
		}
		warns := strings.Join(cfg.Warnings, "\n")
		if c.warn == "" && strings.Contains(warns, "no_runner_after_secs") || c.warn != "" && !strings.Contains(warns, c.warn) {
			t.Errorf("%q: warnings %q", c.extra, warns)
		}
	}
}
