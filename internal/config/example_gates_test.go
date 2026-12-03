package config

import (
	"strings"
	"testing"
)

// TestExampleHasTheGateKeys: the example documents the gate keys with
// their defaults.
func TestExampleHasTheGateKeys(t *testing.T) {
	src := Example()
	for _, want := range []string{`# preflight_workflow = ""`, `# refuse_conflicting = false`, `# required_line = ""`, `# required_line_repos = []`} {
		if !strings.Contains(src, want) {
			t.Errorf("example lacks %s", want)
		}
	}
}
