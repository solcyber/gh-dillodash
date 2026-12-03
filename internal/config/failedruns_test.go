package config

import (
	"strings"
	"testing"
)

func TestFailedRunsParse(t *testing.T) {
	src := `
[reviews]
repos = ["acme/infra"]
[workflows.failed_runs]
enabled = true
every_secs = 120
[[workflows.failed_runs.follow]]
repo = "acme/infra"
workflow = "lander.yml"
branch_glob = "land/*"
[[workflows.failed_runs.follow]]
repo = "acme/app"
workflow = "ci.yaml"
branch_glob = "fix/*"
lookback_hours = 12
`
	c, err := Parse([]byte(src), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	f := c.FailedRuns
	if f == nil || f.EverySecs != 120 || len(f.Follow) != 2 {
		t.Fatalf("failed_runs = %+v", f)
	}
	a, b := f.Follow[0], f.Follow[1]
	if a.Repo.String() != "acme/infra" || a.Workflow != "lander.yml" || a.BranchGlob != "land/*" || a.LookbackHours != DefaultFailedRunsLookbackHours {
		t.Errorf("follow[0] = %+v", a)
	}
	if b.Workflow != "ci.yaml" || b.LookbackHours != 12 {
		t.Errorf("follow[1] = %+v", b)
	}
	if len(c.Warnings) != 0 {
		t.Errorf("warnings: %v", c.Warnings)
	}
}

func TestFailedRunsOffByDefault(t *testing.T) {
	c, err := Parse([]byte("[reviews]\nrepos = [\"acme/infra\"]\n"), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if c.FailedRuns != nil {
		t.Errorf("failed_runs on without a table: %+v", c.FailedRuns)
	}
	// a table with follow entries but no enabled key stays off, with a warning
	src := "[reviews]\nrepos = [\"acme/infra\"]\n[workflows.failed_runs]\n[[workflows.failed_runs.follow]]\nrepo = \"acme/infra\"\nworkflow = \"lander.yml\"\nbranch_glob = \"land/*\"\n"
	c, err = Parse([]byte(src), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if c.FailedRuns != nil || !strings.Contains(strings.Join(c.Warnings, "\n"), "enabled: missing") {
		t.Errorf("no enabled key: %+v %v", c.FailedRuns, c.Warnings)
	}
}

func TestFailedRunsParseErrors(t *testing.T) {
	base := "[reviews]\nrepos = [\"acme/infra\"]\n[workflows.failed_runs]\nenabled = true\n"
	entry := func(lines ...string) string {
		return "[[workflows.failed_runs.follow]]\n" + strings.Join(lines, "\n") + "\n"
	}
	for _, c := range []struct{ name, src, want string }{
		{"bad repo", entry(`repo = "infra"`, `workflow = "a.yml"`, `branch_glob = "x/*"`), `[[workflows.failed_runs.follow]] #1 repo: must be "owner/name"`},
		{"no workflow", entry(`repo = "acme/infra"`, `branch_glob = "x/*"`), `workflow: must be a workflow file's name`},
		{"workflow path", entry(`repo = "acme/infra"`, `workflow = ".github/workflows/a.yml"`, `branch_glob = "x/*"`), `workflow: must be a workflow file's name`},
		{"workflow not yaml", entry(`repo = "acme/infra"`, `workflow = "a.json"`, `branch_glob = "x/*"`), `workflow: must be a workflow file's name`},
		{"no glob", entry(`repo = "acme/infra"`, `workflow = "a.yml"`), `branch_glob: name the branches to follow`},
		{"bad glob", entry(`repo = "acme/infra"`, `workflow = "a.yml"`, `branch_glob = "x/[a"`), `branch_glob: "x/[a" is not a valid pattern`},
		{"zero lookback", entry(`repo = "acme/infra"`, `workflow = "a.yml"`, `branch_glob = "x/*"`, `lookback_hours = 0`), `lookback_hours: must be at least 1`},
		{"follow not tables", "follow = \"acme/infra\"\n", "follow: expected [[workflows.failed_runs.follow]] entries"},
	} {
		_, err := Parse([]byte(base+c.src), "t", Overrides{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestFailedRunsParseWarnings(t *testing.T) {
	base := "[reviews]\nrepos = [\"acme/infra\"]\n[workflows.failed_runs]\nenabled = true\n"
	e := "[[workflows.failed_runs.follow]]\nrepo = \"acme/infra\"\nworkflow = \"lander.yml\"\nbranch_glob = \"land/*\"\n"
	c, err := Parse([]byte(base+"every_secs = 5\n"+e+strings.Replace(e, "acme/infra", "Acme/Infra", 1)), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	w := strings.Join(c.Warnings, "\n")
	if c.FailedRuns.EverySecs != MinFailedRunsEverySecs || !strings.Contains(w, "every_secs: 5 is below the floor of 60") {
		t.Errorf("floor: %d, %v", c.FailedRuns.EverySecs, c.Warnings)
	}
	if !strings.Contains(w, "is followed twice") || len(c.FailedRuns.Follow) != 1 {
		t.Errorf("duplicate: %+v %v", c.FailedRuns.Follow, c.Warnings)
	}
	c, err = Parse([]byte(base), "t", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	if c.FailedRuns != nil || !strings.Contains(strings.Join(c.Warnings, "\n"), "no [[workflows.failed_runs.follow]] entries") {
		t.Errorf("nothing to follow: %+v %v", c.FailedRuns, c.Warnings)
	}
}

// TestFailedRunsExampleIsTheDefaults: the example's failed_runs table,
// turned on, is the defaults plus its one follow entry.
func TestFailedRunsExampleIsTheDefaults(t *testing.T) {
	on := strings.ReplaceAll(Example(), "enabled = false", "enabled = true")
	c, err := Parse([]byte(on), "on", Overrides{})
	if err != nil {
		t.Fatal(err)
	}
	fr := c.FailedRuns
	if fr == nil || fr.EverySecs != DefaultFailedRunsEverySecs || len(fr.Follow) != 1 {
		t.Fatalf("failed_runs = %+v", fr)
	}
	f := fr.Follow[0]
	if f.Repo.String() != "acme/infra" || f.Workflow != "lander.yml" || f.BranchGlob != "land/*" || f.LookbackHours != DefaultFailedRunsLookbackHours {
		t.Errorf("follow = %+v", f)
	}
}
