package config

import (
	"strings"
	"testing"
)

// TestMinReasonAtLeastOne: a minimum reason of 0 would let an empty
// reason through the command's grammar; it is raised to 1 with a warning.
func TestMinReasonAtLeastOne(t *testing.T) {
	cfg, err := Parse([]byte(`
[reviews]
repos = ["acme/infra"]

[workflows.release_pr]
enabled = true
release_now_min_reason = 0

[workflows.terraform_approve]
enabled = true
outside_window_min_reason = 0
`), "test.toml", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ReleasePR.ReleaseNowMinReason != 1 || cfg.TerraformApprove.OutsideWindowMinReason != 1 {
		t.Errorf("got %d and %d, want 1 and 1", cfg.ReleasePR.ReleaseNowMinReason, cfg.TerraformApprove.OutsideWindowMinReason)
	}
	all := strings.Join(cfg.Warnings, "\n")
	if !strings.Contains(all, "release_now_min_reason") || !strings.Contains(all, "outside_window_min_reason") {
		t.Errorf("warnings name both keys: %q", cfg.Warnings)
	}
}
