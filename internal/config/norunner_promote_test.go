package config

import "testing"

// TestPromoteNoRunnerAfter: promote takes release_pr's no_runner_after_secs
// by default, its own key over it, and works without release_pr at all.
func TestPromoteNoRunnerAfter(t *testing.T) {
	for _, c := range []struct {
		name, toml string
		want       int
	}{
		{"no release_pr", "[workflows.promote]\nenabled = true\n", 600},
		{"release_pr's", "[workflows.release_pr]\nenabled = true\nno_runner_after_secs = 1200\n[workflows.promote]\nenabled = true\n", 1200},
		{"its own", "[workflows.release_pr]\nenabled = true\nno_runner_after_secs = 1200\n[workflows.promote]\nenabled = true\nno_runner_after_secs = 0\n", 0},
	} {
		cfg, err := Parse([]byte(minimal+c.toml), c.name, Overrides{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if cfg.Promote == nil || cfg.Promote.NoRunnerAfterSecs != c.want {
			t.Errorf("%s: %+v, want %d", c.name, cfg.Promote, c.want)
		}
	}
}
