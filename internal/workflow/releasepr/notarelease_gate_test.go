package releasepr

import (
	"regexp"
	"testing"

	"github.com/solcyber/gh-dillodash/internal/workflow"
)

// A PR into production that is no release (a dependency bump) is not
// held to the release job's gates: with required_line set and no gate
// line in its body, or in conflict, it reads "not a cut", never
// "blocked", and its turn is no failure.
func TestNotAReleaseIsNotBlocked(t *testing.T) {
	w, app := newWF(t, true)
	w.cfg.RequiredLine = regexp.MustCompile(`(?m)^\*\*Release gate [0-9.]+: `)
	pr := makeRelease(relOpts{kind: KindOther, author: "dependabot[bot]"})
	pr.Body = "Bumps a dependency."
	pr.Mergeable = "CONFLICTING"
	if what, _ := w.blockedWhy(pr); what != "" {
		t.Errorf("blocked: %q", what)
	}
	if k := w.kindChipText(pr); k != "not a cut" {
		t.Errorf("kind chip %q", k)
	}
	if tu := w.turn(app, pr); tu.Kind == workflow.TurnFailed {
		t.Errorf("a failure: %+v", tu)
	}
}
