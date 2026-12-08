package waitingruns

import (
	"testing"

	"github.com/solcyber/gh-dillodash/internal/model"
)

// o opens a run's html_url only when it is an https link on the GitHub
// host; anything else opens the run's page built from its id.
func TestRunURLStaysOnTheHost(t *testing.T) {
	_, app := newWF(t)
	built := "https://github.com/acme/infra/actions/runs/124"
	for link, want := range map[string]string{
		"https://github.com/acme/infra/actions/runs/124": "https://github.com/acme/infra/actions/runs/124",
		"https://evil.example/acme/infra":                built,
		"http://github.com/acme/infra":                   built,
		"https://github.com@evil.example/x":              built,
		"file:///etc/passwd":                             built,
		"":                                               built,
	} {
		it := &Item{Repo: infra, Run: model.WorkflowRun{ID: 124, HTMLURL: link}}
		if got := runURL(app, it); got != want {
			t.Errorf("%q: %q, want %q", link, got, want)
		}
	}
}
