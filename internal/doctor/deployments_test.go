package doctor

import (
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/config"
	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/ghapi/fake"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestDeploymentsReachWarnsAndNeverFails: config check reads each followed
// environment's newest deployment once; a repo it cannot read is a
// warning naming the permission, an environment with no deployment a
// note, and neither fails the check.
func TestDeploymentsReachWarnsAndNeverFails(t *testing.T) {
	app := model.Repo{Owner: "acme", Name: "app"}
	hidden := model.Repo{Owner: "acme", Name: "hidden"}
	cfg := cfgWith(infra)
	dp := config.DefaultDeployments()
	dp.Follow = []config.DeploymentFollow{
		{Repo: app, Environments: []string{"beta", "release"}},
		{Repo: hidden, Environments: []string{"prod"}},
	}
	cfg.Deployments = dp

	gh := fake.New("alice")
	gh.Open = map[model.Repo]ghapi.ListResult{infra: {Permission: "ADMIN"}}
	gh.Deploys = map[string][]model.Deployment{"acme/app@beta": {{ID: 7, Ref: "main", CreatedAt: time.Now()}}}
	gh.DeployFail = map[model.Repo]error{hidden: &ghapi.Error{Status: 404, Message: "Not Found"}}
	out, err := reportWith(t, gh, cfg)
	if err != nil {
		t.Fatalf("an unreadable followed repo never fails the check: %v\n%s", err, out)
	}
	for _, want := range []string{
		"deployments          on  3 environments in acme/app, acme/hidden; read every 900s; stale after 48h",
		"warning: acme/hidden prod: not found",
		"check the repo's name, and that the token can see acme/hidden",
		"note: acme/app release: no deployment yet",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "acme/app beta:") {
		t.Errorf("a readable environment with a deployment says nothing:\n%s", out)
	}
	if got := gh.Reads["deployments"]; got != 3 {
		t.Errorf("deployments reads = %d, want one per followed environment (3)", got)
	}
	if got := gh.Reads["deployment_statuses"]; got != 0 {
		t.Errorf("config check reads no statuses, read %d", got)
	}
}
