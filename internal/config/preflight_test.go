package config

import (
	"strings"
	"testing"
)

// TestPreflightKeys: preflight_workflow and refuse_conflicting parse
// under [workflows.terraform_approve], both off by default; a path in
// preflight_workflow is an error.
func TestPreflightKeys(t *testing.T) {
	cfg, err := Parse([]byte(minimal+"[workflows.terraform_approve]\nenabled = true\n"), "default", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if ta := cfg.TerraformApprove; ta.PreflightWorkflow != "" || ta.RefuseConflicting {
		t.Errorf("defaults: %+v", ta)
	}
	cfg, err = Parse([]byte(minimal+"[workflows.terraform_approve]\nenabled = true\npreflight_workflow = \"preflight.yml\"\nrefuse_conflicting = true\n"), "set", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if ta := cfg.TerraformApprove; ta.PreflightWorkflow != "preflight.yml" || !ta.RefuseConflicting || len(cfg.Warnings) != 0 {
		t.Errorf("set: %+v %v", ta, cfg.Warnings)
	}
	if _, err := Parse([]byte(minimal+"[workflows.terraform_approve]\nenabled = true\npreflight_workflow = \".github/workflows/preflight.yml\"\n"), "path", Overrides{}); err == nil || !strings.Contains(err.Error(), "preflight_workflow") {
		t.Errorf("a path: %v", err)
	}
	if _, err := Parse([]byte(minimal+"[workflows.terraform_approve]\nenabled = true\nrefuse_conflicting = \"yes\"\n"), "bool", Overrides{}); err == nil || !strings.Contains(err.Error(), "refuse_conflicting") {
		t.Errorf("not a boolean: %v", err)
	}
}
