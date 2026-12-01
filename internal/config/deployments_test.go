package config

import (
	"strings"
	"testing"
)

func TestDeploymentsParse(t *testing.T) {
	src := `
[reviews]
repos = ["acme/infra"]
[workflows.deployments]
enabled = true
every_secs = 600
stale_after_hours = 72
[[workflows.deployments.follow]]
repo = "acme/app"
environments = ["beta", "release"]
[[workflows.deployments.follow]]
repo = "acme/web-portal"
environments = ["preview"]
`
	c, err := Parse([]byte(src), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	d := c.Deployments
	if d == nil || d.EverySecs != 600 || d.StaleAfterHours != 72 || len(d.Follow) != 2 {
		t.Fatalf("deployments = %+v", d)
	}
	if d.Follow[0].Repo.String() != "acme/app" || strings.Join(d.Follow[0].Environments, ",") != "beta,release" || d.Follow[1].Environments[0] != "preview" {
		t.Errorf("follow = %+v", d.Follow)
	}
	if len(c.Warnings) != 0 {
		t.Errorf("warnings: %v", c.Warnings)
	}
}

func TestDeploymentsParseErrors(t *testing.T) {
	base := "[reviews]\nrepos = [\"acme/infra\"]\n[workflows.deployments]\nenabled = true\n"
	for _, c := range []struct{ name, src, want string }{
		{"bad repo", "[[workflows.deployments.follow]]\nrepo = \"app\"\nenvironments = [\"beta\"]\n", `[[workflows.deployments.follow]] #1 repo: must be "owner/name"`},
		{"no environments", "[[workflows.deployments.follow]]\nrepo = \"acme/app\"\nenvironments = []\n", "[[workflows.deployments.follow]] #1 environments: list at least one environment of acme/app"},
		{"missing environments", "[[workflows.deployments.follow]]\nrepo = \"acme/app\"\n", "environments: list at least one environment"},
		{"empty name", "[[workflows.deployments.follow]]\nrepo = \"acme/app\"\nenvironments = [\" \"]\n", "environments: an environment name is empty"},
		{"zero stale", "stale_after_hours = 0\n[[workflows.deployments.follow]]\nrepo = \"acme/app\"\nenvironments = [\"beta\"]\n", "stale_after_hours: must be at least 1"},
		{"follow not tables", "follow = \"acme/app\"\n", "follow: expected [[workflows.deployments.follow]] entries"},
	} {
		_, err := Parse([]byte(base+c.src), "t", Overrides{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestDeploymentsParseWarnings(t *testing.T) {
	base := "[reviews]\nrepos = [\"acme/infra\"]\n[workflows.deployments]\nenabled = true\n"
	c, err := Parse([]byte(base+"every_secs = 5\n[[workflows.deployments.follow]]\nrepo = \"acme/app\"\nenvironments = [\"beta\", \"Beta\"]\n"), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	w := strings.Join(c.Warnings, "\n")
	if c.Deployments.EverySecs != MinDeploymentsEverySecs || !strings.Contains(w, "every_secs: 5 is below the floor of 60") {
		t.Errorf("floor: %d, %v", c.Deployments.EverySecs, c.Warnings)
	}
	if !strings.Contains(w, "Beta in acme/app is followed twice") || len(c.Deployments.Follow[0].Environments) != 1 {
		t.Errorf("duplicate: %+v %v", c.Deployments.Follow, c.Warnings)
	}
	// enabled with nothing to follow stays off, with a warning
	c, err = Parse([]byte(base), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if c.Deployments != nil || !strings.Contains(strings.Join(c.Warnings, "\n"), "no [[workflows.deployments.follow]] entries") {
		t.Errorf("nothing to follow: %+v %v", c.Deployments, c.Warnings)
	}
}
