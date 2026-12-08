package releasepr

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/solcyber/gh-dillodash/internal/ghapi"
	"github.com/solcyber/gh-dillodash/internal/model"
)

// TestDiscoveryFailureBacksOff: a discovery that failed is not run again
// on the next refresh (each run is the org's repo list plus a rulesets
// read per repo) but after discoverRetry; the warning stands meanwhile.
func TestDiscoveryFailureBacksOff(t *testing.T) {
	w, app := newWF(t, false)
	w.cfg.Auto = true
	w.cfg.Repos = nil
	w.cfg.Cache = filepath.Join(t.TempDir(), "c.json")
	w.cfg.Ruleset = "Release Standard"
	app.Fake.Orgs = map[string][]model.RepoListing{"acme": {{Name: "web-portal"}, {Name: "infra"}}}
	app.Fake.RepoRulesets = map[model.Repo][]model.Ruleset{portal: {{Name: "Release Standard"}}}
	app.Fake.Fail["org_repos"] = &ghapi.Error{Status: 502, Message: "Bad Gateway"}
	now := utc(1, 0)
	for i := range 3 {
		names, warn := w.repoNames(context.Background(), app.Fake, now.Add(time.Duration(i)*time.Minute))
		if len(names) != 0 || !strings.Contains(warn, "release repos not discovered") {
			t.Fatalf("refresh %d: %v %q", i, names, warn)
		}
	}
	if n := app.Fake.Reads["org_repos"]; n != 1 {
		t.Fatalf("three refreshes in three minutes read the org's repos %d times", n)
	}
	delete(app.Fake.Fail, "org_repos")
	names, warn := w.repoNames(context.Background(), app.Fake, now.Add(discoverRetry))
	if warn != "" || len(names) != 1 || names[0] != portal || app.Fake.Reads["org_repos"] != 2 {
		t.Errorf("after the back-off: %v %q %v", names, warn, app.Fake.Reads)
	}
}

// TestDiscoverySkipsAnUnreadableRepo: one repo whose rulesets cannot be
// read is left out with a warning (kept, when the last list had it);
// the others are discovered, and the partial list is retried after
// discoverRetry rather than kept for the whole ttl.
func TestDiscoverySkipsAnUnreadableRepo(t *testing.T) {
	w, app := newWF(t, false)
	w.cfg.Auto = true
	w.cfg.Repos = nil
	w.cfg.Cache = filepath.Join(t.TempDir(), "c.json")
	w.cfg.Ruleset = "Release Standard"
	admin := model.Repo{Owner: "acme", Name: "admin-portal"}
	app.Fake.Orgs = map[string][]model.RepoListing{"acme": {{Name: "web-portal"}, {Name: "infra"}, {Name: "admin-portal"}}}
	app.Fake.RepoRulesets = map[model.Repo][]model.Ruleset{
		portal: {{Name: "Release Standard"}}, infra: {{Name: "Release Standard"}}, admin: {{Name: "Release Standard"}},
	}
	app.Fake.RulesetFail = map[model.Repo]error{infra: &ghapi.Error{Status: 404, Message: "Not Found"}}
	now := utc(1, 0)
	names, warn := w.repoNames(context.Background(), app.Fake, now)
	if len(names) != 2 || names[0] != admin || names[1] != portal {
		t.Fatalf("the readable repos are discovered: %v %q", names, warn)
	}
	if !strings.Contains(warn, "rulesets of 1 repos") || !strings.Contains(warn, "infra") {
		t.Errorf("the skipped repo is named: %q", warn)
	}
	if _, warn2 := w.repoNames(context.Background(), app.Fake, now.Add(time.Minute)); warn2 != warn || app.Fake.Reads["org_repos"] != 1 {
		t.Errorf("within the back-off: %q %v", warn2, app.Fake.Reads)
	}
	// the last list had admin-portal; now its rulesets fail too
	app.Fake.RulesetFail = map[model.Repo]error{infra: &ghapi.Error{Status: 404}, admin: &ghapi.Error{Status: 500}}
	names, _ = w.repoNames(context.Background(), app.Fake, now.Add(discoverRetry))
	if app.Fake.Reads["org_repos"] != 2 || len(names) != 2 || names[0] != admin || names[1] != portal {
		t.Errorf("retried after discoverRetry, keeping a repo the last list had: %v %v", names, app.Fake.Reads)
	}
	app.Fake.RulesetFail = nil
	names, warn = w.repoNames(context.Background(), app.Fake, now.Add(2*discoverRetry))
	if warn != "" || len(names) != 3 {
		t.Errorf("a whole discovery clears the warning: %v %q", names, warn)
	}
}

// TestDiscoveryCutShortDoesNotBackOff: a discovery that failed because
// the refresh's context ended is tried again on the next refresh.
func TestDiscoveryCutShortDoesNotBackOff(t *testing.T) {
	w, app := newWF(t, false)
	w.cfg.Auto = true
	w.cfg.Repos = nil
	w.cfg.Cache = filepath.Join(t.TempDir(), "c.json")
	w.cfg.Ruleset = "Release Standard"
	app.Fake.Orgs = map[string][]model.RepoListing{"acme": {{Name: "web-portal"}}}
	app.Fake.RepoRulesets = map[model.Repo][]model.Ruleset{portal: {{Name: "Release Standard"}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	app.Fake.Fail["org_repos"] = context.Canceled
	now := utc(1, 0)
	if names, _ := w.repoNames(ctx, app.Fake, now); names != nil {
		t.Fatalf("cut short: %v", names)
	}
	delete(app.Fake.Fail, "org_repos")
	if names, warn := w.repoNames(context.Background(), app.Fake, now.Add(time.Minute)); warn != "" || len(names) != 1 {
		t.Errorf("the next refresh discovers: %v %q", names, warn)
	}
}
