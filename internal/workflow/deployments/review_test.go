package deployments

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestOOpensOnlyTheGitHubHost: a status's links are whatever its creator
// wrote; o opens one only on the GitHub host, else the history page.
func TestOOpensOnlyTheGitHubHost(t *testing.T) {
	for _, c := range []struct{ link, want string }{
		{"https://github.com/acme/app/actions/runs/7", "https://github.com/acme/app/actions/runs/7"},
		{"https://evil.example/x", ""},
		{"https://github.com@evil.example/x", ""},
		{"http://github.com/acme/app", ""},
		{"https://github.com:8443/acme/app", ""},
	} {
		got := ghapi.OnWebHost(c.link, "github.com")
		if got != (c.want != "") {
			t.Errorf("%s: OnWebHost %v", c.link, got)
		}
	}
}

// TestAFinishedDeploymentIsNeverStale: only an unfinished one stalls.
func TestAFinishedDeploymentIsNeverStale(t *testing.T) {
	for state, final := range map[string]bool{"success": true, "failure": true, "error": true, "inactive": true,
		"queued": false, "pending": false, "in_progress": false, "waiting": false, "no status": false} {
		if Final(state) != final {
			t.Errorf("Final(%q) = %v", state, !final)
		}
	}
	it := &Item{Deploy: &model.Deployment{}}
	if Final(it.State()) {
		t.Error("a deployment with no status counts as finished")
	}
}
