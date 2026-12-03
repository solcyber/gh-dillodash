package doctor

import (
	"regexp"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
)

// TestReportGates: config check names what terraform_approve checks
// before A posts (preflight_workflow, refuse_conflicting) and what reads
// a release blocked before NOW (required_line, blocked_line, a conflict).
func TestReportGates(t *testing.T) {
	cfg := cfgWith(infra)
	cfg.TerraformApprove = config.DefaultTerraformApprove()
	cfg.ReleasePR = config.DefaultReleasePR()
	out, err := report(t, "alice", "keyring", cfg)
	if err != nil {
		t.Fatalf("err %v\n%s", err, out)
	}
	if strings.Contains(out, "before A posts:") || !strings.Contains(out, "blocked before NOW: a conflict with main") {
		t.Errorf("defaults:\n%s", out)
	}
	cfg.TerraformApprove.PreflightWorkflow = "preflight.yml"
	cfg.TerraformApprove.RefuseConflicting = true
	cfg.ReleasePR.RequiredLine = regexp.MustCompile(`^Gate `)
	cfg.ReleasePR.BlockedLine = regexp.MustCompile(`^Gate .*BLOCKED`)
	cfg.ReleasePR.UnblockedLine = regexp.MustCompile(`^Waiver: `)
	out, _ = report(t, "alice", "keyring", cfg)
	for _, want := range []string{
		"before A posts: preflight.yml passed on the head (preflight_workflow); no conflict with the base (refuse_conflicting)",
		"blocked before NOW: no line matching required_line (not on hotfix/ heads); a line matching blocked_line with none matching unblocked_line; a conflict with main",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
