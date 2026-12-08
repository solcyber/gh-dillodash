package config

import (
	"strings"
	"testing"
)

// TestEmptyWaitingRunsValuesWarn: waiting_runs took repos = [] as
// "auto" and cache = "" as the default, both silently. Each is said now,
// and the config still loads (a config that loaded before keeps loading).
func TestEmptyWaitingRunsValuesWarn(t *testing.T) {
	for _, tc := range []struct{ toml, want string }{
		{"repos = []", `[workflows.waiting_runs] repos: an empty list reads no repos: using "auto"`},
		{`cache = ""`, "[workflows.waiting_runs] cache: is empty: using "},
		{`cache = "  "`, "[workflows.waiting_runs] cache: is empty: using "},
	} {
		data := "[reviews]\nrepos = [\"acme/infra\"]\n[workflows.waiting_runs]\nenabled = true\n" + tc.toml + "\n"
		c, err := Parse([]byte(data), "x.toml", Overrides{})
		if err != nil {
			t.Fatalf("%s: still loads: %v", tc.toml, err)
		}
		if w := strings.Join(c.Warnings, "\n"); !strings.Contains(w, tc.want) {
			t.Errorf("%s: %q not in:\n%s", tc.toml, tc.want, w)
		}
	}
}

// TestZeroSecsWarn: a 0 for a duration that has no "off" was taken as
// the default without a word.
func TestZeroSecsWarn(t *testing.T) {
	data := "[reviews]\nrepos = [\"acme/infra\"]\nci_recheck_secs = 0\n" +
		"[workflows.release_pr]\nenabled = true\nrepos = [\"acme/infra\"]\nprogress_timeout_secs = 0\nmerged_keep_secs = 0\ndeploy_stuck_secs = 0\ndeploy_refresh_secs = 0\n"
	c, err := Parse([]byte(data), "x.toml", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	w := strings.Join(c.Warnings, "\n")
	for _, k := range []string{"[reviews] ci_recheck_secs: 0 means the default, using 900", "progress_timeout_secs: 0 means the default", "merged_keep_secs: 0 means the default",
		"deploy_stuck_secs: 0 means the default", "deploy_refresh_secs: 0 means the default"} {
		if !strings.Contains(w, k) {
			t.Errorf("missing %q in:\n%s", k, w)
		}
	}
	if c.Reviews.CIRecheckSecs != 900 || c.ReleasePR.MergedKeepSecs != 43200 {
		t.Errorf("defaults not used: %d %d", c.Reviews.CIRecheckSecs, c.ReleasePR.MergedKeepSecs)
	}
}
