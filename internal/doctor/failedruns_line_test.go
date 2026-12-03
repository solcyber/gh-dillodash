package doctor

import (
	"strings"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestFailedRunsLineNamesEachRepoOnce: two followed workflows in one
// repo name the repo once on the failed_runs line.
func TestFailedRunsLineNamesEachRepoOnce(t *testing.T) {
	cfg := cfgWith(infra)
	fr := config.DefaultFailedRuns()
	fr.Follow = []config.FailedRunsFollow{
		{Repo: infra, Workflow: "lander.yml", BranchGlob: "land/*", LookbackHours: 48},
		{Repo: infra, Workflow: "checks.yml", BranchGlob: "main", LookbackHours: 48},
		{Repo: model.Repo{Owner: "acme", Name: "web"}, Workflow: "checks.yml", BranchGlob: "main", LookbackHours: 48},
	}
	cfg.FailedRuns = fr
	gh := fake.New("alice")
	gh.Open = map[model.Repo]ghapi.ListResult{infra: {Permission: "ADMIN"}}
	out, err := reportWith(t, gh, cfg)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := "failed_runs          on  3 workflows in acme/infra, acme/web; read every 300s"; !strings.Contains(out, want) {
		t.Errorf("missing %q in:\n%s", want, out)
	}
}
