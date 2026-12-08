package main

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
)

// TestAutoUpdateEnvWarnsOnAnUnknownValue: DILLODASH_AUTO_UPDATE=junk
// was ignored without a word.
func TestAutoUpdateEnvWarnsOnAnUnknownValue(t *testing.T) {
	for v, warn := range map[string]bool{"": false, "0": false, "on": false, " YES ": false, "junk": true, "2": true} {
		cfg := config.Default()
		got := autoUpdateEnv(cfg, func(string) string { return v })
		if (got != "") != warn || (warn && !strings.Contains(got, "ignored")) {
			t.Errorf("DILLODASH_AUTO_UPDATE=%q: warning %q", v, got)
		}
		if warn && !cfg.Update.Auto {
			t.Errorf("DILLODASH_AUTO_UPDATE=%q changed [update] auto", v)
		}
	}
}
