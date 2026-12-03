package doctor

import (
	"regexp"
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestReportRequiredLineRepos: config check names the repos
// required_line applies to.
func TestReportRequiredLineRepos(t *testing.T) {
	cfg := cfgWith(infra)
	cfg.ReleasePR = config.DefaultReleasePR()
	cfg.ReleasePR.RequiredLine = regexp.MustCompile(`^Gate `)
	cfg.ReleasePR.RequiredLineRepos = []model.Repo{{Owner: "acme", Name: "web"}}
	out, _ := report(t, "alice", "keyring", cfg)
	if want := "no line matching required_line in acme/web (not on hotfix/ heads)"; !strings.Contains(out, want) {
		t.Errorf("missing %q in:\n%s", want, out)
	}
}
